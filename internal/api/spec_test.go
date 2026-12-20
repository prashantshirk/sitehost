package api

// Spec section 11 tests: SSE delivery, temp cleanup, concurrency,
// log retention, quota-over behaviour, secret redaction in build logs.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
)

func (e *testEnv) makeProject(t *testing.T, token, slug, framework string) string {
	t.Helper()
	status, project := e.do(t, "POST", "/api/projects", token, map[string]any{
		"name": slug, "slug": slug, "framework": framework,
	})
	if status != 201 {
		t.Fatalf("create project %s: %d %v", slug, status, project)
	}
	return project["id"].(string)
}

func (e *testEnv) deployAndWait(t *testing.T, token, projectID string, files map[string]string) map[string]any {
	t.Helper()
	status, dep := e.uploadZip(t, token, projectID, zipBytes(t, files))
	if status != 202 {
		t.Fatalf("upload status %d: %v", status, dep)
	}
	return e.waitDeployment(t, token, dep["id"].(string))
}

// SSE: replayed lines, live appended lines, and the terminal done event.
func TestSSELogDeliveryLiveAndReplay(t *testing.T) {
	env := setup(t)
	token := env.login(t, "sse@example.com")
	projectID := env.makeProject(t, token, "sse-site", "plain")

	// A queued deployment with no job: stream stays open so we can observe
	// a live line, not just replay.
	d := &domain.Deployment{
		ID: domain.NewID(), ProjectID: projectID, Source: "zip",
		Status: "queued", Framework: domain.FrameworkPlain,
		CreatedAt: time.Now().UTC(), QueuedAt: time.Now().UTC(),
	}
	if err := env.srv.Store.CreateDeployment(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	env.srv.logs.Append(d.ID, "replayed line")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET",
		env.api.URL+"/api/deployments/"+d.ID+"/logs/stream", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("stream status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type %q", ct)
	}

	lines := make(chan string, 32)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	readUntil := func(want string) {
		t.Helper()
		deadline := time.After(8 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("stream closed before %q", want)
				}
				if strings.Contains(line, want) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %q", want)
			}
		}
	}
	readUntil("replayed line")
	env.srv.logs.Append(d.ID, "live line while streaming")
	readUntil("live line while streaming")

	// Cross-tenant stream is refused (404, no lines leaked).
	other := env.login(t, "sse-other@example.com")
	req2, _ := http.NewRequest("GET", env.api.URL+"/api/deployments/"+d.ID+"/logs/stream", nil)
	req2.Header.Set("Authorization", "Bearer "+other)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != 404 {
		t.Fatalf("cross-tenant stream status %d", resp2.StatusCode)
	}
	cancel()

	// Terminal deployment: full replay then done event, stream closes.
	done := env.deployAndWait(t, token, projectID, map[string]string{"index.html": "<h1>sse</h1>"})
	if done["status"] != "success" {
		t.Fatalf("deploy: %v", done)
	}
	req3, _ := http.NewRequest("GET", env.api.URL+"/api/deployments/"+done["id"].(string)+"/logs/stream", nil)
	req3.Header.Set("Authorization", "Bearer "+token)
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if !strings.Contains(string(raw), "data:") || !strings.Contains(string(raw), "event: done") ||
		!strings.Contains(string(raw), `"success"`) {
		t.Fatalf("terminal stream missing replay/done: %s", raw)
	}
}

// Staged ZIPs and build temp dirs are removed after success AND failure.
func TestTemporaryFilesCleanedUp(t *testing.T) {
	env := setup(t)
	token := env.login(t, "tmp@example.com")
	projectID := env.makeProject(t, token, "tmp-site", "plain")

	ok := env.deployAndWait(t, token, projectID, map[string]string{"index.html": "<h1>ok</h1>"})
	if ok["status"] != "success" {
		t.Fatalf("deploy: %v", ok)
	}
	bad := env.deployAndWait(t, token, projectID, map[string]string{"readme.txt": "no index"})
	if bad["status"] != "failed" {
		t.Fatalf("expected failed: %v", bad)
	}
	for _, sub := range []string{"uploads", "tmp"} {
		entries, err := os.ReadDir(filepath.Join(env.dataDir, sub))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			names := []string{}
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Fatalf("%s not cleaned: %v", sub, names)
		}
	}
	// Publisher-side publish temp dir is empty too.
	entries, _ := os.ReadDir(filepath.Join(env.pubRoot, "temporary"))
	if len(entries) != 0 {
		t.Fatalf("publisher temporary not cleaned: %d entries", len(entries))
	}
}

// Parallel uploads to one project: accepted ones all reach a terminal state,
// excess is refused cleanly (429), never 5xx, and the live site is intact.
func TestConcurrentDeploymentRequests(t *testing.T) {
	env := setup(t)
	token := env.login(t, "conc@example.com")
	projectID := env.makeProject(t, token, "conc-site", "plain")

	const n = 6
	type result struct {
		status int
		id     string
		err    error
	}
	results := make(chan result, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			data := zipBytes(t, map[string]string{
				"index.html": fmt.Sprintf("<h1>version-%d</h1>", i),
			})
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			part, _ := mw.CreateFormFile("file", "site.zip")
			part.Write(data)
			mw.Close()
			req, _ := http.NewRequest("POST",
				env.api.URL+"/api/projects/"+projectID+"/deployments", &buf)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				results <- result{err: err}
				return
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			out := map[string]any{}
			json.Unmarshal(raw, &out)
			id, _ := out["id"].(string)
			results <- result{status: resp.StatusCode, id: id}
		}(i)
	}
	wg.Wait()
	close(results)

	accepted := []string{}
	for r := range results {
		if r.err != nil {
			t.Fatalf("concurrent upload error: %v", r.err)
		}
		switch r.status {
		case 202:
			if r.id == "" {
				t.Fatal("202 without deployment id")
			}
			accepted = append(accepted, r.id)
		case 429: // queue cap: clean refusal, not corruption
		default:
			t.Fatalf("concurrent upload status %d", r.status)
		}
	}
	if len(accepted) == 0 {
		t.Fatal("no deployment accepted")
	}
	seen := map[string]bool{}
	for _, id := range accepted {
		if seen[id] {
			t.Fatalf("duplicate deployment id %s", id)
		}
		seen[id] = true
		done := env.waitDeployment(t, token, id)
		if done["status"] != "success" {
			t.Fatalf("concurrent deployment %s ended %v", id, done["status"])
		}
	}
	body := env.serve(t, "conc-site.localhost", "/")
	if !strings.Contains(body, "version-") {
		t.Fatalf("live site corrupted after concurrency: %q", body)
	}
}

// Only the newest 10 deployment logs per project are retained on disk.
func TestLogRetentionTen(t *testing.T) {
	env := setup(t)
	token := env.login(t, "logs@example.com")
	projectID := env.makeProject(t, token, "logs-site", "plain")

	ids := []string{}
	for i := 0; i < domain.LogsRetained+3; i++ {
		done := env.deployAndWait(t, token, projectID, map[string]string{
			"index.html": fmt.Sprintf("<h1>%d</h1>", i),
		})
		if done["status"] != "success" {
			t.Fatalf("deploy %d: %v", i, done)
		}
		ids = append(ids, done["id"].(string))
	}
	entries, err := os.ReadDir(filepath.Join(env.dataDir, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > domain.LogsRetained {
		t.Fatalf("retained %d log files, want <= %d", len(entries), domain.LogsRetained)
	}
	// Oldest deployment's log is gone; newest is still readable via API.
	if _, err := os.Stat(filepath.Join(env.dataDir, "logs", ids[0]+".log")); !os.IsNotExist(err) {
		t.Fatalf("oldest log not pruned (stat err=%v)", err)
	}
	status, out := env.do(t, "GET", "/api/deployments/"+ids[len(ids)-1]+"/logs", token, nil)
	if status != 200 {
		t.Fatalf("newest logs status %d", status)
	}
	if lines, _ := out["lines"].([]any); len(lines) == 0 {
		t.Fatal("newest deployment has no log lines")
	}
}

// Over account quota: new deploys are blocked, the existing site keeps serving.
func TestQuotaOverExistingSiteStillServes(t *testing.T) {
	env := setup(t)
	token := env.login(t, "quota@example.com")
	projectID := env.makeProject(t, token, "quota-site", "plain")
	done := env.deployAndWait(t, token, projectID, map[string]string{"index.html": "<h1>live</h1>"})
	if done["status"] != "success" {
		t.Fatalf("deploy: %v", done)
	}

	// Simulate an account at the 500 MB cap (retained releases etc.).
	ctx := context.Background()
	p, err := env.srv.Store.GetProject(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	p.StorageBytes = domain.MaxAccountStorage
	if err := env.srv.Store.UpdateProject(ctx, p); err != nil {
		t.Fatal(err)
	}

	status, out := env.uploadZip(t, token, projectID,
		zipBytes(t, map[string]string{"index.html": "<h1>new</h1>"}))
	if status != 422 {
		t.Fatalf("over-quota deploy status %d: %v", status, out)
	}
	if code := env.serveStatus(t, "quota-site.localhost", "/"); code != 200 {
		t.Fatalf("existing site status %d while over quota", code)
	}
	if body := env.serve(t, "quota-site.localhost", "/"); !strings.Contains(body, "live") {
		t.Fatalf("existing site changed while over quota: %q", body)
	}
}

// A build script echoing an env value must not leak it into deployment logs.
func TestSecretInBuildOutputRedactedFromLogs(t *testing.T) {
	if _, err := os.Stat("/usr/bin/npm"); err != nil {
		// npm may live elsewhere on PATH; exec lookup happens in runCommand.
		// Only skip when clearly absent from PATH too.
		found := false
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if _, err := os.Stat(filepath.Join(dir, "npm")); err == nil {
				found = true
			}
		}
		if !found {
			t.Skip("npm not available")
		}
	}
	env := setup(t)
	token := env.login(t, "secret@example.com")
	projectID := env.makeProject(t, token, "secret-site", "react-vite")
	const secretValue = "super-secret-env-value-12345"
	status, _ := env.do(t, "PUT", "/api/projects/"+projectID+"/env", token,
		map[string]string{"key": "MY_SECRET", "value": secretValue})
	if status != 200 {
		t.Fatalf("put env %d", status)
	}
	pkg := `{"name":"s","private":true,"scripts":{"build":"node -e \"console.log('leak:', process.env.MY_SECRET); require('fs').mkdirSync('dist',{recursive:true}); require('fs').writeFileSync('dist/index.html','<h1>built</h1>')\""}}`
	done := env.deployAndWait(t, token, projectID, map[string]string{"package.json": pkg})
	if done["status"] != "success" {
		t.Fatalf("build deploy: %v", done)
	}
	_, out := env.do(t, "GET", "/api/deployments/"+done["id"].(string)+"/logs", token, nil)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), secretValue) {
		t.Fatalf("env secret leaked into deployment logs: %s", raw)
	}
	if !strings.Contains(string(raw), "leak:") {
		t.Fatalf("build output missing from logs entirely: %s", raw)
	}
}
