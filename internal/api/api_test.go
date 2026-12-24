package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prashantshirk/sitehost/internal/config"
	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/publisher"
	"github.com/prashantshirk/sitehost/internal/store"
)

type testEnv struct {
	api     *httptest.Server
	pub     *httptest.Server
	srv     *Server
	dataDir string
	pubRoot string
}

func setup(t *testing.T) *testEnv {
	t.Helper()
	return newEnv(t, true)
}

func newEnv(t *testing.T, startWorker bool) *testEnv {
	t.Helper()
	pubRoot := t.TempDir()
	pubSvc, err := publisher.New(pubRoot, "localhost", "test-hmac-key-0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := httptest.NewServer(pubSvc.Handler())
	t.Cleanup(pub.Close)
	dataDir := t.TempDir()
	cfg := &config.Config{
		Env: "local", APIAddr: ":0", PublisherURL: pub.URL, Domain: "localhost",
		DataDir: dataDir, DevAuthSecret: "dev-secret", PublisherHMACKey: "test-hmac-key-0123456789abcdef",
		CORSOrigins: []string{"http://localhost:5173"}, WebDistDir: t.TempDir(),
		GithubWebhookSecret: "webhook-secret",
	}
	srv, err := New(cfg, store.NewMemory(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if startWorker {
		srv.StartWorker(ctx)
	}
	api := httptest.NewServer(srv.Handler())
	t.Cleanup(api.Close)
	return &testEnv{api: api, pub: pub, srv: srv, dataDir: dataDir, pubRoot: pubRoot}
}

func (e *testEnv) do(t *testing.T, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.api.URL+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (e *testEnv) login(t *testing.T, email string) string {
	t.Helper()
	status, out := e.do(t, "POST", "/api/dev/login", "", map[string]string{"email": email, "name": "Test"})
	if status != 200 {
		t.Fatalf("login status %d: %v", status, out)
	}
	return out["token"].(string)
}

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(content))
	}
	zw.Close()
	return buf.Bytes()
}

func (e *testEnv) uploadZip(t *testing.T, token, projectID string, data []byte) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "site.zip")
	part.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", e.api.URL+"/api/projects/"+projectID+"/deployments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (e *testEnv) waitDeployment(t *testing.T, token, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		_, out := e.do(t, "GET", "/api/deployments/"+id, token, nil)
		if s, _ := out["status"].(string); s == "success" || s == "failed" || s == "cancelled" {
			return out
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("deployment did not finish")
	return nil
}

func TestEndToEndZipDeployRollbackPause(t *testing.T) {
	env := setup(t)
	token := env.login(t, "owner@example.com")

	status, project := env.do(t, "POST", "/api/projects", token, map[string]any{
		"name": "My Site", "slug": "my-site", "framework": "plain",
	})
	if status != 201 {
		t.Fatalf("create project %d %v", status, project)
	}
	projectID := project["id"].(string)

	// Deploy v1.
	status, dep := env.uploadZip(t, token, projectID, zipBytes(t, map[string]string{
		"index.html": "<h1>v1</h1>",
	}))
	if status != 202 {
		t.Fatalf("upload %d %v", status, dep)
	}
	dep1 := env.waitDeployment(t, token, dep["id"].(string))
	if dep1["status"] != "success" {
		t.Fatalf("deploy v1: %v", dep1)
	}
	body := env.serve(t, "my-site.localhost", "/")
	if !strings.Contains(body, "v1") {
		t.Fatalf("served body %q", body)
	}

	// Failed deploy (no index.html) must not replace v1.
	_, dep = env.uploadZip(t, token, projectID, zipBytes(t, map[string]string{"readme.txt": "no index"}))
	failed := env.waitDeployment(t, token, dep["id"].(string))
	if failed["status"] != "failed" {
		t.Fatalf("expected failed, got %v", failed)
	}
	if body := env.serve(t, "my-site.localhost", "/"); !strings.Contains(body, "v1") {
		t.Fatalf("failed deploy replaced site: %q", body)
	}

	// Deploy v2, then rollback to v1.
	_, dep = env.uploadZip(t, token, projectID, zipBytes(t, map[string]string{"index.html": "<h1>v2</h1>"}))
	dep2 := env.waitDeployment(t, token, dep["id"].(string))
	if dep2["status"] != "success" {
		t.Fatalf("deploy v2: %v", dep2)
	}
	if body := env.serve(t, "my-site.localhost", "/"); !strings.Contains(body, "v2") {
		t.Fatalf("v2 not live: %q", body)
	}
	status, rollback := env.do(t, "POST", "/api/deployments/"+dep1["id"].(string)+"/rollback", token, nil)
	if status != 202 {
		t.Fatalf("rollback %d %v", status, rollback)
	}
	env.waitDeployment(t, token, rollback["id"].(string))
	if body := env.serve(t, "my-site.localhost", "/"); !strings.Contains(body, "v1") {
		t.Fatalf("rollback not live: %q", body)
	}

	// Pause -> 503, resume -> 200.
	env.do(t, "POST", "/api/projects/"+projectID+"/pause", token, nil)
	if code := env.serveStatus(t, "my-site.localhost", "/"); code != 503 {
		t.Fatalf("paused status %d", code)
	}
	env.do(t, "POST", "/api/projects/"+projectID+"/resume", token, nil)
	if code := env.serveStatus(t, "my-site.localhost", "/"); code != 200 {
		t.Fatalf("resumed status %d", code)
	}

	// Unknown host must not expose the site.
	if code := env.serveStatus(t, "evil.localhost", "/"); code != 404 {
		t.Fatalf("unknown host status %d", code)
	}
	// SPA fallback for extensionless route.
	if body := env.serve(t, "my-site.localhost", "/some/route"); !strings.Contains(body, "v1") {
		t.Fatalf("spa fallback %q", body)
	}
}

func (e *testEnv) serve(t *testing.T, host, path string) string {
	t.Helper()
	req, _ := http.NewRequest("GET", e.pub.URL+path, nil)
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return string(raw)
}
func (e *testEnv) serveStatus(t *testing.T, host, path string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", e.pub.URL+path, nil)
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestCrossTenantIsolationAndQuota(t *testing.T) {
	env := setup(t)
	alice := env.login(t, "alice@example.com")
	bob := env.login(t, "bob@example.com")
	_, project := env.do(t, "POST", "/api/projects", alice, map[string]any{"name": "Alice Site", "slug": "alice-site"})
	projectID := project["id"].(string)
	if status, _ := env.do(t, "GET", "/api/projects/"+projectID, bob, nil); status != 404 {
		t.Fatalf("cross-tenant read status %d", status)
	}
	if status, _ := env.uploadZip(t, bob, projectID, zipBytes(t, map[string]string{"index.html": "x"})); status != 404 {
		t.Fatalf("cross-tenant deploy status %d", status)
	}
	// Slug collision.
	if status, _ := env.do(t, "POST", "/api/projects", bob, map[string]any{"name": "Copy", "slug": "alice-site"}); status != 409 {
		t.Fatalf("slug collision status %d", status)
	}
	// Reserved slug.
	if status, _ := env.do(t, "POST", "/api/projects", bob, map[string]any{"name": "App", "slug": "app"}); status != 422 {
		t.Fatalf("reserved slug status %d", status)
	}
	// Project quota: alice already has 1, add 4 more, 6th must fail.
	for i := 0; i < 4; i++ {
		env.do(t, "POST", "/api/projects", alice, map[string]any{"name": "P", "slug": "alice-p" + string(rune('a'+i))})
	}
	if status, _ := env.do(t, "POST", "/api/projects", alice, map[string]any{"name": "P6", "slug": "alice-p6"}); status != 422 {
		t.Fatalf("quota status %d", status)
	}
	// Unauthenticated.
	if status, _ := env.do(t, "GET", "/api/projects", "", nil); status != 401 {
		t.Fatalf("unauth status %d", status)
	}
	// Admin gate.
	if status, _ := env.do(t, "GET", "/api/admin/overview", alice, nil); status != 403 {
		t.Fatalf("admin gate status %d", status)
	}
	admin := env.login(t, "admin@localhost")
	if status, _ := env.do(t, "GET", "/api/admin/overview", admin, nil); status != 200 {
		t.Fatalf("admin status %d", status)
	}
}

func TestMaliciousZipRejected(t *testing.T) {
	env := setup(t)
	token := env.login(t, "mallory@example.com")
	_, project := env.do(t, "POST", "/api/projects", token, map[string]any{"name": "M", "slug": "mallory-site"})
	projectID := project["id"].(string)
	status, out := env.uploadZip(t, token, projectID, zipBytes(t, map[string]string{
		"../evil.txt": "x", "index.html": "ok",
	}))
	if status != 422 {
		t.Fatalf("traversal zip status %d %v", status, out)
	}
}

func TestGithubWebhookSignatureAndDedupe(t *testing.T) {
	env := setup(t)
	// Forged signature rejected.
	req, _ := http.NewRequest("POST", env.api.URL+"/api/github/webhook", strings.NewReader(`{"ref":"refs/heads/main"}`))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("forged webhook status %d", resp.StatusCode)
	}
}

func TestEnvVarsMasked(t *testing.T) {
	env := setup(t)
	token := env.login(t, "env@example.com")
	_, project := env.do(t, "POST", "/api/projects", token, map[string]any{"name": "E", "slug": "env-site"})
	projectID := project["id"].(string)
	status, _ := env.do(t, "PUT", "/api/projects/"+projectID+"/env", token,
		map[string]string{"key": "VITE_API_URL", "value": "https://api.example.com"})
	if status != 200 {
		t.Fatalf("put env %d", status)
	}
	// List must not contain the value.
	req, _ := http.NewRequest("GET", env.api.URL+"/api/projects/"+projectID+"/env", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ := http.DefaultClient.Do(req)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(raw), "api.example.com") {
		t.Fatalf("env value leaked: %s", raw)
	}
}

func TestAdminSuspendFailClosedWhenPublisherDown(t *testing.T) {
	env := setup(t)
	userTok := env.login(t, "tenant@example.com")
	adminTok := env.login(t, "admin@localhost")
	st, proj := env.do(t, "POST", "/api/projects", userTok, map[string]any{"name": "S", "slug": "suspend-test"})
	if st != 201 {
		t.Fatalf("create = %d", st)
	}
	pid := proj["id"].(string)
	// Stop publisher to simulate VM1 unreachability.
	env.pub.Close()
	st, _ = env.do(t, "POST", "/api/admin/projects/"+pid+"/suspend", adminTok, nil)
	if st != 502 {
		t.Fatalf("suspend with publisher down = %d, want 502 fail-closed", st)
	}
	_, got := env.do(t, "GET", "/api/projects/"+pid, userTok, nil)
	if got["status"] != "active" {
		t.Fatalf("project status = %v, want active", got["status"])
	}
}

func TestDeleteNeverPublishedProjectReleasesSlug(t *testing.T) {
	env := setup(t)
	tok := env.login(t, "slug@example.com")
	st, proj := env.do(t, "POST", "/api/projects", tok, map[string]any{"name": "My App", "slug": "reuse-me"})
	if st != 201 {
		t.Fatalf("create = %d", st)
	}
	pid := proj["id"].(string)
	// Never-published project can be permanently deleted in 1 step and frees slug.
	st, _ = env.do(t, "DELETE", "/api/projects/"+pid+"?permanent=true", tok, nil)
	if st != 200 {
		t.Fatalf("permanent delete = %d, want 200", st)
	}
	st, _ = env.do(t, "POST", "/api/projects", tok, map[string]any{"name": "My App 2", "slug": "reuse-me"})
	if st != 201 {
		t.Fatalf("recreate with released slug = %d, want 201", st)
	}
}

func TestUpdateMeAndListProjectsExcludesDeleted(t *testing.T) {
	env := setup(t)
	tok := env.login(t, "profile@example.com")

	st, me := env.do(t, "PATCH", "/api/me", tok, map[string]any{
		"name":      "Prashant Updated",
		"avatarUrl": "data:image/png;base64,iVBORw0KGgo=",
	})
	if st != 200 || me["name"] != "Prashant Updated" || me["avatarUrl"] != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("PATCH /api/me = %d %v", st, me)
	}
	st, me2 := env.do(t, "GET", "/api/me", tok, nil)
	if st != 200 || me2["name"] != "Prashant Updated" || me2["avatarUrl"] != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("GET /api/me = %d %v", st, me2)
	}
	st, _ = env.do(t, "PATCH", "/api/me", tok, map[string]any{"avatarUrl": "javascript:alert(1)"})
	if st != 422 {
		t.Fatalf("invalid avatar = %d, want 422", st)
	}

	// Soft-deleted project must be hidden from GET /api/projects by default.
	st, p1 := env.do(t, "POST", "/api/projects", tok, map[string]any{"name": "Keep", "slug": "keep-site"})
	if st != 201 {
		t.Fatalf("create p1 = %d", st)
	}
	st, p2 := env.do(t, "POST", "/api/projects", tok, map[string]any{"name": "Gone", "slug": "gone-site"})
	if st != 201 {
		t.Fatalf("create p2 = %d", st)
	}
	st, _ = env.do(t, "DELETE", "/api/projects/"+p2["id"].(string), tok, nil)
	if st != 200 {
		t.Fatalf("delete p2 = %d", st)
	}
	req, _ := http.NewRequest("GET", env.api.URL+"/api/projects", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	json.NewDecoder(resp.Body).Decode(&list)
	if len(list) != 1 || list[0]["id"] != p1["id"] {
		t.Fatalf("GET /api/projects = %v, want only p1", list)
	}
}

func TestDeleteProjectUnlinksRepoAndServes404(t *testing.T) {
	env := setup(t)
	tok := env.login(t, "unlink@example.com")
	me, err := env.srv.Store.GetProfileByEmail(context.Background(), "unlink@example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	inst := &domain.GithubInstallation{ID: domain.NewID(), InstallationID: 99, OwnerID: me.ID, AccountLogin: "u", CreatedAt: now}
	if err := env.srv.Store.UpsertInstallation(context.Background(), inst); err != nil {
		t.Fatal(err)
	}
	repo := &domain.GithubRepository{
		ID: domain.NewID(), InstallationID: inst.ID, GithubInstallationID: 99,
		OwnerID: me.ID, GithubRepoID: 9901, FullName: "u/demo", DefaultBranch: "main", ProductionBranch: "main", CreatedAt: now,
	}
	if err := env.srv.Store.UpsertRepository(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	st, proj := env.do(t, "POST", "/api/projects", tok, map[string]any{"name": "Demo", "slug": "unlink-demo"})
	if st != 201 {
		t.Fatalf("create = %d", st)
	}
	pid := proj["id"].(string)
	st, _ = env.do(t, "POST", "/api/github/repositories", tok, map[string]any{"repositoryId": repo.ID, "projectId": pid, "productionBranch": "main"})
	if st != 200 && st != 201 {
		t.Fatalf("link = %d", st)
	}

	// Publish a ZIP so CurrentDeploymentID is non-empty (soft-delete path).
	st, dep := env.uploadZip(t, tok, pid, zipBytes(t, map[string]string{"index.html": "<h1>live</h1>"}))
	if st != 201 && st != 202 {
		t.Fatalf("upload = %d", st)
	}
	if final := env.waitDeployment(t, tok, dep["id"].(string)); final["status"] != "success" {
		t.Fatalf("deployment = %v", final)
	}

	st, _ = env.do(t, "DELETE", "/api/projects/"+pid, tok, nil)
	if st != 200 {
		t.Fatalf("delete = %d", st)
	}

	// Repository must be unlinked so it can be re-imported.
	req, _ := http.NewRequest("GET", env.api.URL+"/api/github/repositories", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var repos []map[string]any
	json.NewDecoder(resp.Body).Decode(&repos)
	if len(repos) != 1 || (repos[0]["projectId"] != nil && repos[0]["projectId"] != "") {
		t.Fatalf("repos after delete = %v, want empty projectId", repos)
	}

	// Publisher must return 404 (not 503 paused) after project deletion.
	siteReq, _ := http.NewRequest("GET", env.pub.URL+"/", nil)
	siteReq.Host = "unlink-demo.localhost"
	siteResp, err := http.DefaultClient.Do(siteReq)
	if err != nil {
		t.Fatal(err)
	}
	siteResp.Body.Close()
	if siteResp.StatusCode != 404 {
		t.Fatalf("deleted site status = %d, want 404", siteResp.StatusCode)
	}
}

func TestGithubLiveSyncAddsNewReposAndRemovesUninstalled(t *testing.T) {
	env := setup(t)
	tok := env.login(t, "sync@example.com")
	me, err := env.srv.Store.GetProfileByEmail(context.Background(), "sync@example.com")
	if err != nil {
		t.Fatal(err)
	}

	appKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(appKey),
	}), 0o600)

	uninstalled := false
	liveRepos := []map[string]any{
		{"id": 101, "full_name": "u/public-site", "default_branch": "main", "private": false},
		{"id": 102, "full_name": "u/private-site", "default_branch": "main", "private": true},
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if uninstalled {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Path {
		case "/app/installations/77/access_tokens":
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{
				"token": "ghs_test", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
			})
		case "/installation/repositories":
			json.NewEncoder(w).Encode(map[string]any{
				"total_count":  len(liveRepos),
				"repositories": liveRepos,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()

	env.srv.Github.AppID = "1"
	env.srv.Github.PrivateKeyPath = keyPath
	env.srv.Github.BaseURL = gh.URL

	inst := &domain.GithubInstallation{
		ID: domain.NewID(), InstallationID: 77, OwnerID: me.ID, AccountLogin: "u", CreatedAt: time.Now().UTC(),
	}
	if err := env.srv.Store.UpsertInstallation(context.Background(), inst); err != nil {
		t.Fatal(err)
	}

	getRepos := func() []map[string]any {
		req, _ := http.NewRequest("GET", env.api.URL+"/api/github/repositories", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out []map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return out
	}

	// Initial fetch syncs both public and private repos live.
	if got := getRepos(); len(got) != 2 {
		t.Fatalf("initial repos = %d, want 2 (%v)", len(got), got)
	}

	// New repo created on GitHub appears automatically on next fetch.
	liveRepos = append(liveRepos, map[string]any{
		"id": 103, "full_name": "u/brand-new", "default_branch": "main", "private": true,
	})
	if got := getRepos(); len(got) != 3 {
		t.Fatalf("after new repo = %d, want 3 (%v)", len(got), got)
	}

	// Uninstalling the GitHub App on GitHub.com clears the installation and repos.
	uninstalled = true
	if got := getRepos(); len(got) != 0 {
		t.Fatalf("after uninstall = %d, want 0 (%v)", len(got), got)
	}
	if insts, _ := env.srv.Store.ListInstallations(context.Background(), me.ID); len(insts) != 0 {
		t.Fatalf("installations after uninstall = %d, want 0", len(insts))
	}
}

func TestRedeployRejectsDuplicateInFlightAndBuilderFailedRecordsLogs(t *testing.T) {
	env := setup(t)
	tok := env.login(t, "retry@example.com")
	st, proj := env.do(t, "POST", "/api/projects", tok, map[string]any{"name": "R", "slug": "retry-guard"})
	if st != 201 {
		t.Fatalf("create = %d", st)
	}
	pid := proj["id"].(string)
	now := time.Now().UTC()
	failedDep := &domain.Deployment{
		ID: domain.NewID(), ProjectID: pid, Source: "github", Status: "failed",
		Branch: "main", CommitSHA: "0123456789abcdef0123456789abcdef01234567",
		Framework: domain.FrameworkReact, QueuedAt: now, CreatedAt: now,
	}
	inFlight := &domain.Deployment{
		ID: domain.NewID(), ProjectID: pid, Source: "github", Status: "building",
		Branch: "main", Framework: domain.FrameworkReact, QueuedAt: now, CreatedAt: now,
	}
	if err := env.srv.Store.CreateDeployment(context.Background(), failedDep); err != nil {
		t.Fatal(err)
	}
	if err := env.srv.Store.CreateDeployment(context.Background(), inFlight); err != nil {
		t.Fatal(err)
	}

	// Redeploy/Retry while another deployment is in flight must return 409.
	st, _ = env.do(t, "POST", "/api/deployments/"+failedDep.ID+"/redeploy", tok, nil)
	if st != 409 {
		t.Fatalf("redeploy while in flight = %d, want 409", st)
	}

	// appendBuilderLogs + GET /api/deployments/{id}/logs persistence.
	env.srv.appendBuilderLogs(inFlight.ID, "Install: npm install\n[vite:build-html] Failed to resolve /src/main.jsx\n")
	st, logResp := env.do(t, "GET", "/api/deployments/"+inFlight.ID+"/logs", tok, nil)
	lines, _ := logResp["lines"].([]any)
	if st != 200 || len(lines) != 2 || !strings.Contains(lines[1].(string), "Failed to resolve /src/main.jsx") {
		t.Fatalf("logs = %d %v", st, logResp)
	}
}
