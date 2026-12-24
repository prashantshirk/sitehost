package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
)

func (e *testEnv) newProject(t *testing.T, token, slug string) *domain.Project {
	t.Helper()
	status, out := e.do(t, "POST", "/api/projects", token, map[string]any{"name": slug, "slug": slug, "framework": "plain"})
	if status != 201 {
		t.Fatalf("create project = %d %v", status, out)
	}
	p, err := e.srv.Store.GetProject(context.Background(), out["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *testEnv) deployZip(t *testing.T, token, projectID, environment, html string) *domain.Deployment {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "site.zip")
	part.Write(zipBytes(t, map[string]string{"index.html": html}))
	mw.WriteField("environment", environment)
	mw.Close()
	req, _ := http.NewRequest("POST", e.api.URL+"/api/projects/"+projectID+"/deployments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var d domain.Deployment
	json.NewDecoder(resp.Body).Decode(&d)
	if resp.StatusCode != 202 {
		t.Fatalf("upload = %d", resp.StatusCode)
	}
	if final := e.waitDeployment(t, token, d.ID); final["status"] != "success" {
		t.Fatalf("deployment = %v", final)
	}
	stored, err := e.srv.Store.GetDeployment(context.Background(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func (e *testEnv) site(t *testing.T, slug string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", e.pub.URL+"/", nil)
	req.Host = slug + ".localhost"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), resp.Header.Get("X-Robots-Tag")
}

func (e *testEnv) seed(t *testing.T, p *domain.Project, d domain.Deployment) *domain.Deployment {
	t.Helper()
	d.ID, d.ProjectID = domain.NewID(), p.ID
	d.CreatedAt, d.QueuedAt = time.Now().UTC(), time.Now().UTC()
	if d.Status == "success" {
		now := time.Now().UTC()
		d.FinishedAt = &now
	}
	if err := e.srv.Store.CreateDeployment(context.Background(), &d); err != nil {
		t.Fatal(err)
	}
	return &d
}

func (e *testEnv) connectRepo(t *testing.T, p *domain.Project) {
	t.Helper()
	if err := e.srv.Store.UpsertRepository(context.Background(), &domain.GithubRepository{
		ID: domain.NewID(), OwnerID: p.OwnerID, GithubRepoID: 7, FullName: "o/site",
		DefaultBranch: "main", ProductionBranch: "main", ProjectID: p.ID,
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *testEnv) push(t *testing.T, ref, sha string, deleted bool) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{
		"ref": ref, "after": sha, "deleted": deleted, "repository": map[string]any{"id": 7},
		"head_commit": map[string]any{"message": "title\n\nbody", "author": map[string]any{"name": "Ann"}},
	})
	mac := hmac.New(sha256.New, []byte("webhook-secret"))
	mac.Write(raw)
	req, _ := http.NewRequest("POST", e.api.URL+"/api/github/webhook", bytes.NewReader(raw))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestPreviewLifecycleFollowsProjectState(t *testing.T) {
	env := setup(t)
	token := env.login(t, "preview@example.com")
	p := env.newProject(t, token, "shop")
	env.deployZip(t, token, p.ID, "production", "<h1>prod</h1>")
	before, _ := env.srv.Store.GetProject(context.Background(), p.ID)
	preview := env.deployZip(t, token, p.ID, "preview", "<h1>preview</h1>")
	slug := preview.SiteSlug(p)

	after, _ := env.srv.Store.GetProject(context.Background(), p.ID)
	if after.CurrentDeploymentID != before.CurrentDeploymentID || after.StorageBytes != before.StorageBytes {
		t.Fatalf("preview altered production: %+v", after)
	}
	if _, body, robots := env.site(t, "shop"); body != "<h1>prod</h1>" || robots != "" {
		t.Fatalf("production = %q robots %q", body, robots)
	}
	if code, body, robots := env.site(t, slug); code != 200 || body != "<h1>preview</h1>" || robots != "noindex" {
		t.Fatalf("preview = %d %q robots %q", code, body, robots)
	}

	admin := env.login(t, "admin@localhost")
	if status, out := env.do(t, "POST", "/api/admin/projects/"+p.ID+"/suspend", admin, nil); status != 200 {
		t.Fatalf("suspend = %d %v", status, out)
	}
	if code, _, _ := env.site(t, slug); code != 503 {
		t.Fatalf("suspended preview = %d", code)
	}
	env.do(t, "POST", "/api/admin/projects/"+p.ID+"/unsuspend", admin, nil)
	if code, _, _ := env.site(t, slug); code != 503 {
		t.Fatalf("unsuspended but still paused preview = %d", code)
	}
	if status, out := env.do(t, "POST", "/api/projects/"+p.ID+"/resume", token, nil); status != 200 {
		t.Fatalf("resume = %d %v", status, out)
	}
	if code, _, _ := env.site(t, slug); code != 200 {
		t.Fatalf("resumed preview = %d", code)
	}
	if status, out := env.do(t, "DELETE", "/api/projects/"+p.ID, token, nil); status != 200 {
		t.Fatalf("delete = %d %v", status, out)
	}
	if code, _, _ := env.site(t, slug); code != 404 {
		t.Fatalf("deleted preview = %d", code)
	}
}

func TestPreviewOnlyProjectDeleteAndLimit(t *testing.T) {
	env := setup(t)
	token := env.login(t, "limit@example.com")
	p := env.newProject(t, token, "many")
	var slugs []string
	for i := 0; i < maxLivePreviews+1; i++ {
		slugs = append(slugs, env.deployZip(t, token, p.ID, "preview", "<h1>p</h1>").SiteSlug(p))
	}
	if code, _, _ := env.site(t, slugs[0]); code != 404 {
		t.Fatalf("oldest preview should be evicted, got %d", code)
	}
	for _, slug := range slugs[1:] {
		if code, _, _ := env.site(t, slug); code != 200 {
			t.Fatalf("preview %s = %d", slug, code)
		}
	}
	if status, out := env.do(t, "DELETE", "/api/projects/"+p.ID+"?permanent=true", token, nil); status != 200 {
		t.Fatalf("delete = %d %v", status, out)
	}
	if code, _, _ := env.site(t, slugs[1]); code != 404 {
		t.Fatalf("preview of deleted project = %d", code)
	}
}

func TestSlugCannotSquatPreviewNames(t *testing.T) {
	env := setup(t)
	token := env.login(t, "squat@example.com")
	status, out := env.do(t, "POST", "/api/projects", token, map[string]any{"name": "x", "slug": "shop--0123abcd"})
	if status != 422 {
		t.Fatalf("squat = %d %v", status, out)
	}
}

func TestWebhookPreviews(t *testing.T) {
	env := newEnv(t, false)
	ctx := context.Background()
	token := env.login(t, "hook@example.com")
	p := env.newProject(t, token, "hooked")
	env.connectRepo(t, p)

	if _, out := env.push(t, "refs/heads/feature", "a1", false); out["ignored"] != true {
		t.Fatalf("previews off = %v", out)
	}
	if status, out := env.do(t, "PATCH", "/api/projects/"+p.ID, token, map[string]any{"previewDeployments": true}); status != 200 || out["previewDeployments"] != true {
		t.Fatalf("enable = %d %v", status, out)
	}
	if _, out := env.push(t, "refs/tags/v1", "a1", false); out["ignored"] != true {
		t.Fatalf("tag = %v", out)
	}
	_, first := env.push(t, "refs/heads/feature", "a1", false)
	_, second := env.push(t, "refs/heads/feature", "a2", false)
	if first["deploymentId"] == nil || second["deploymentId"] != first["deploymentId"] {
		t.Fatalf("coalesce = %v %v", first, second)
	}
	d, _ := env.srv.Store.GetDeployment(ctx, first["deploymentId"].(string))
	if d.CommitSHA != "a2" || d.CommitMessage != "title" || d.CommitAuthor != "Ann" || !d.IsPreview() {
		t.Fatalf("coalesced row = %+v", d)
	}
	stale := *d
	stale.CommitSHA = "a1"
	env.push(t, "refs/heads/feature", "a3", false)
	_, other := env.push(t, "refs/heads/other", "b1", false)
	if other["deploymentId"] == nil || other["deploymentId"] == first["deploymentId"] {
		t.Fatalf("preview branches merged = %v", other)
	}
	if _, out := env.push(t, "refs/heads/third", "c1", false); out["reason"] != "too many queued deployments" {
		t.Fatalf("cap = %v", out)
	}
	if _, out := env.push(t, "refs/heads/main", "m1", false); out["deploymentId"] == nil || out["deploymentId"] == first["deploymentId"] {
		t.Fatalf("production merged = %v", out)
	}
	env.srv.setStatus(ctx, &stale, "building")
	if stale.CommitSHA != "a3" {
		t.Fatalf("worker kept stale commit %s", stale.CommitSHA)
	}
	if status, out := env.push(t, "refs/heads/feature", "", true); status != 200 || out["removed"] != true {
		t.Fatalf("delete branch = %d %v", status, out)
	}
	if d, _ = env.srv.Store.GetDeployment(ctx, d.ID); d.Status != "cancelled" {
		t.Fatalf("building preview after branch delete = %s", d.Status)
	}
}

func TestBranchDeletionTakesPreviewOffline(t *testing.T) {
	env := setup(t)
	token := env.login(t, "gone@example.com")
	p := env.newProject(t, token, "gone")
	env.connectRepo(t, p)
	preview := env.deployZip(t, token, p.ID, "preview", "<h1>b</h1>")
	slug := preview.SiteSlug(p)
	artifact := t.TempDir() + "/a.zip"
	writeFile(t, artifact, zipBytes(t, map[string]string{"index.html": "<h1>branch</h1>"}))
	branch := env.seed(t, p, domain.Deployment{Source: "github", Status: "success", Branch: "feature", Environment: domain.EnvironmentPreview})
	if _, err := env.srv.publishArtifact(context.Background(), branch, p, artifact); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := env.site(t, branch.SiteSlug(p)); code != 200 {
		t.Fatalf("branch preview = %d", code)
	}
	env.push(t, "refs/heads/feature", "", true)
	if code, _, _ := env.site(t, branch.SiteSlug(p)); code != 404 {
		t.Fatalf("after branch delete = %d", code)
	}
	if code, _, _ := env.site(t, slug); code != 200 {
		t.Fatalf("unrelated preview = %d", code)
	}
}

func TestRollbackTargetsRealRelease(t *testing.T) {
	env := setup(t)
	token := env.login(t, "roll@example.com")
	p := env.newProject(t, token, "roll")
	first := env.deployZip(t, token, p.ID, "production", "<h1>v1</h1>")
	env.deployZip(t, token, p.ID, "production", "<h1>v2</h1>")

	rollback := func(id string) *domain.Deployment {
		status, out := env.do(t, "POST", "/api/deployments/"+id+"/rollback", token, nil)
		if status != 202 {
			t.Fatalf("rollback = %d %v", status, out)
		}
		final := env.waitDeployment(t, token, out["id"].(string))
		if final["status"] != "success" || final["rollbackable"] != true || final["url"] == nil {
			t.Fatalf("rollback result = %v", final)
		}
		d, _ := env.srv.Store.GetDeployment(context.Background(), out["id"].(string))
		return d
	}
	row := rollback(first.ID)
	rollback(row.ID)
	if _, body, _ := env.site(t, "roll"); body != "<h1>v1</h1>" {
		t.Fatalf("after rollback from rollback row = %q", body)
	}

	env.deployZip(t, token, p.ID, "production", "<h1>v3</h1>")
	env.deployZip(t, token, p.ID, "production", "<h1>v4</h1>")
	env.deployZip(t, token, p.ID, "production", "<h1>v5</h1>")
	for _, action := range []string{"rollback", "redeploy"} {
		if status, out := env.do(t, "POST", "/api/deployments/"+first.ID+"/"+action, token, nil); status != 422 {
			t.Fatalf("unretained %s = %d %v", action, status, out)
		}
	}
}

func TestCancelBuildingNeverPublishes(t *testing.T) {
	env := newEnv(t, false)
	ctx := context.Background()
	token := env.login(t, "cancel@example.com")
	p := env.newProject(t, token, "cancel")
	path := env.dataDir + "/uploads/c.zip"
	writeFile(t, path, zipBytes(t, map[string]string{"index.html": "<h1>no</h1>"}))
	d := env.seed(t, p, domain.Deployment{Source: "zip", Status: "building", SourcePath: path})
	stale := *d

	if status, out := env.do(t, "POST", "/api/deployments/"+d.ID+"/cancel", token, nil); status != 200 || out["status"] != "cancelled" {
		t.Fatalf("cancel = %d %v", status, out)
	}
	writeFile(t, path, zipBytes(t, map[string]string{"index.html": "<h1>no</h1>"}))
	env.srv.localBuildAndPublish(ctx, &stale, p)
	if stale.Status != "cancelled" {
		t.Fatalf("status = %s", stale.Status)
	}
	if code, _, _ := env.site(t, "cancel"); code != 404 {
		t.Fatalf("cancelled build published: %d", code)
	}
}

func TestSuspendDuringBuildSurvivesCompletion(t *testing.T) {
	env := newEnv(t, false)
	ctx := context.Background()
	token := env.login(t, "mid@example.com")
	p := env.newProject(t, token, "midbuild")
	stale := *p
	current, _ := env.srv.Store.GetProject(ctx, p.ID)
	current.Status = "suspended"
	env.srv.Store.UpdateProject(ctx, current)

	d := env.seed(t, p, domain.Deployment{Source: "zip", Status: "publishing"})
	env.srv.succeedDeployment(ctx, d, &stale, 10)
	if after, _ := env.srv.Store.GetProject(ctx, p.ID); after.Status != "suspended" {
		t.Fatalf("status reverted to %s", after.Status)
	}
	preview := env.seed(t, p, domain.Deployment{Source: "zip", Status: "publishing", Environment: domain.EnvironmentPreview})
	env.srv.succeedDeployment(ctx, preview, &stale, 10)
	if preview.Status != "failed" {
		t.Fatalf("preview on suspended project = %s", preview.Status)
	}
}

func TestPromoteAndMyDeployments(t *testing.T) {
	env := newEnv(t, false)
	token := env.login(t, "promo@example.com")
	other := env.login(t, "other@example.com")
	p := env.newProject(t, token, "promo")
	env.newProject(t, other, "theirs")
	preview := env.seed(t, p, domain.Deployment{Source: "github", Status: "success", Branch: "feature", CommitSHA: "abc", CommitMessage: "m", CommitAuthor: "a", Environment: domain.EnvironmentPreview})
	zip := env.seed(t, p, domain.Deployment{Source: "zip", Status: "success", Environment: domain.EnvironmentPreview})

	if status, _ := env.do(t, "POST", "/api/deployments/"+preview.ID+"/promote", other, nil); status != 404 {
		t.Fatalf("cross-tenant promote = %d", status)
	}
	if status, _ := env.do(t, "POST", "/api/deployments/"+zip.ID+"/promote", token, nil); status != 422 {
		t.Fatalf("zip promote = %d", status)
	}
	for _, action := range []string{"redeploy", "rollback"} {
		if status, _ := env.do(t, "POST", "/api/deployments/"+zip.ID+"/"+action, token, nil); status != 422 {
			t.Fatalf("zip preview %s = %d", action, status)
		}
	}
	status, out := env.do(t, "POST", "/api/deployments/"+preview.ID+"/promote", token, nil)
	if status != 202 || out["environment"] != "production" || out["commitSha"] != "abc" || out["branch"] != "feature" || out["commitMessage"] != "m" {
		t.Fatalf("promote = %d %v", status, out)
	}

	list := func(tok string) []domain.Deployment {
		req, _ := http.NewRequest("GET", env.api.URL+"/api/deployments", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var got []domain.Deployment
		json.NewDecoder(resp.Body).Decode(&got)
		return got
	}
	mine := list(token)
	if len(mine) != 3 || mine[0].ProjectName != "promo" {
		t.Fatalf("mine = %+v", mine)
	}
	if theirs := list(other); len(theirs) != 0 {
		t.Fatalf("leaked = %+v", theirs)
	}
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteCancelsBuildsAndRefusesWhilePublishing(t *testing.T) {
	env := newEnv(t, false)
	token := env.login(t, "del@example.com")
	p := env.newProject(t, token, "doomed")
	d := env.seed(t, p, domain.Deployment{Source: "zip", Status: "publishing", Environment: domain.EnvironmentPreview})
	for _, query := range []string{"", "?permanent=true"} {
		if status, out := env.do(t, "DELETE", "/api/projects/"+p.ID+query, token, nil); status != 409 {
			t.Fatalf("delete while publishing%s = %d %v", query, status, out)
		}
	}
	d.Status = "building"
	env.srv.Store.UpdateDeployment(context.Background(), d)
	if status, out := env.do(t, "DELETE", "/api/projects/"+p.ID, token, nil); status != 200 {
		t.Fatalf("delete while building = %d %v", status, out)
	}
	if d, _ = env.srv.Store.GetDeployment(context.Background(), d.ID); d.Status != "cancelled" {
		t.Fatalf("build after delete = %s", d.Status)
	}
}

func TestPreviewURLOnlyOnLiveNewestRow(t *testing.T) {
	env := setup(t)
	token := env.login(t, "url@example.com")
	p := env.newProject(t, token, "urls")
	url := func(id string) any {
		_, out := env.do(t, "GET", "/api/deployments/"+id, token, nil)
		return out["url"]
	}
	seed := func() *domain.Deployment {
		d := env.seed(t, p, domain.Deployment{Source: "github", Status: "success", Branch: "feature", Environment: domain.EnvironmentPreview})
		d.ReleaseID = d.ID
		env.srv.Store.UpdateDeployment(context.Background(), d)
		return d
	}
	older := seed()
	time.Sleep(20 * time.Millisecond)
	newer := seed()
	if url(older.ID) != nil || url(newer.ID) == nil {
		t.Fatalf("older = %v newer = %v", url(older.ID), url(newer.ID))
	}
	env.connectRepo(t, p)
	env.push(t, "refs/heads/feature", "", true)
	if url(older.ID) != nil || url(newer.ID) != nil {
		t.Fatalf("after branch delete: %v %v", url(older.ID), url(newer.ID))
	}

	first := env.deployZip(t, token, p.ID, "preview", "<h1>0</h1>")
	for i := 0; i < maxLivePreviews; i++ {
		env.deployZip(t, token, p.ID, "preview", "<h1>n</h1>")
	}
	if got := url(first.ID); got != nil {
		t.Fatalf("evicted preview url = %v", got)
	}

	last := env.deployZip(t, token, p.ID, "preview", "<h1>z</h1>")
	env.do(t, "DELETE", "/api/projects/"+p.ID, token, nil)
	env.do(t, "POST", "/api/projects/"+p.ID+"/restore", token, nil)
	if got := url(last.ID); got != nil {
		t.Fatalf("restored project preview url = %v", got)
	}
}

func TestPreviewThroughBuilderCallbacks(t *testing.T) {
	env := newBuilderEnv(t)
	ctx := context.Background()
	p := env.project
	start := func(branch string) (*domain.Deployment, func(string, map[string]any) (int, map[string]any)) {
		now := time.Now().UTC()
		d := &domain.Deployment{
			ID: domain.NewID(), ProjectID: p.ID, Source: "github", Status: "queued", CommitSHA: "abc123",
			Branch: branch, Environment: domain.EnvironmentPreview, Framework: domain.FrameworkPlain,
			QueuedAt: now, CreatedAt: now,
		}
		env.st.CreateDeployment(ctx, d)
		env.st.EnqueueJob(ctx, &domain.Job{ID: domain.NewID(), DeploymentID: d.ID, State: "queued", CreatedAt: now})
		select {
		case body := <-env.dispatched:
			if inputs := body["inputs"].(map[string]any); inputs["deployment_id"] != d.ID || inputs["project_slug"] != p.Slug {
				t.Fatalf("dispatch inputs = %v", inputs)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("builder was never dispatched")
		}
		token := env.oidcToken("run-" + branch)
		return d, func(path string, body map[string]any) (int, map[string]any) {
			body["deployment_id"], body["project_slug"] = d.ID, p.Slug
			raw, _ := json.Marshal(body)
			req, _ := http.NewRequest("POST", env.api.URL+path, bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			out := map[string]any{}
			json.NewDecoder(resp.Body).Decode(&out)
			return resp.StatusCode, out
		}
	}
	artifact := zipBytes(t, map[string]string{"index.html": "<h1>branch build</h1>"})
	sum := sha256.Sum256(artifact)
	tokenRequest := func() map[string]any {
		return map[string]any{"output_sha256": hex.EncodeToString(sum[:]), "output_bytes": len(artifact)}
	}

	d, call := start("live")
	status, out := call("/api/builder/publish-token", tokenRequest())
	if status != 200 {
		t.Fatalf("publish-token = %d %v", status, out)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "artifact.zip")
	part.Write(artifact)
	mw.Close()
	req, _ := http.NewRequest("POST", out["publish_url"].(string), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Publish-Token", out["publish_token"].(string))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if status, out = call("/api/builder/complete", map[string]any{"status": "success"}); status != 200 {
		t.Fatalf("complete = %d %v", status, out)
	}
	done, _ := env.st.GetDeployment(ctx, d.ID)
	after, _ := env.st.GetProject(ctx, p.ID)
	if done.Status != "success" || after.CurrentDeploymentID != "" {
		t.Fatalf("status = %s current = %q", done.Status, after.CurrentDeploymentID)
	}
	if code, body, _ := (&testEnv{pub: env.pub}).site(t, d.SiteSlug(p)); code != 200 || body != "<h1>branch build</h1>" {
		t.Fatalf("preview = %d %q", code, body)
	}

	d, call = start("cancelled")
	current, _ := env.st.GetDeployment(ctx, d.ID)
	if !env.srv.cancelDeployment(ctx, current, p) {
		t.Fatal("cancel rejected")
	}
	if status, out = call("/api/builder/publish-token", tokenRequest()); status != 409 {
		t.Fatalf("publish-token after cancel = %d %v", status, out)
	}

	_, call = start("paused")
	after.Status = "paused"
	env.st.UpdateProject(ctx, after)
	if status, out = call("/api/builder/publish-token", tokenRequest()); status != 422 || out["publish_token"] != nil {
		t.Fatalf("publish-token while paused = %d %v", status, out)
	}
}

func TestLogStreamDeliversEveryLineOnce(t *testing.T) {
	env := newEnv(t, false)
	ctx := context.Background()
	token := env.login(t, "logs@example.com")
	p := env.newProject(t, token, "logs")
	d := env.seed(t, p, domain.Deployment{Source: "zip", Status: "building"})

	hub := env.srv.logs
	written := make(chan struct{})
	go func() {
		defer close(written)
		for i := 0; i < 300; i++ {
			hub.Append("race", "n"+strconv.Itoa(i))
		}
	}()
	snapshot, ch := hub.Subscribe("race")
	<-written
	seen := len(snapshot) + len(ch)
	hub.Unsubscribe("race", ch)
	if seen != 300 {
		t.Fatalf("snapshot plus channel = %d lines, want 300", seen)
	}

	env.srv.logs.Append(d.ID, "before")
	req, _ := http.NewRequest("GET", env.api.URL+"/api/deployments/"+d.ID+"/logs/stream", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	first, _ := reader.ReadString('\n')
	for i := 0; i < 50; i++ {
		env.srv.logs.Append(d.ID, "line")
	}
	env.srv.setStatus(ctx, d, "cancelled", "final")
	rest, _ := io.ReadAll(reader)
	all := first + string(rest)
	if strings.Count(all, " before") != 1 || strings.Count(all, " line") != 50 {
		t.Fatalf("stream = %s", all)
	}
	if final := strings.Index(all, " final"); final < 0 || final > strings.Index(all, "event: done") {
		t.Fatalf("final line missing before done: %s", all)
	}
}

func (e *testEnv) publishDirect(t *testing.T, p *domain.Project, d *domain.Deployment) {
	t.Helper()
	path := t.TempDir() + "/artifact.zip"
	if err := os.WriteFile(path, zipBytes(t, map[string]string{"index.html": "late"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.srv.publishArtifact(context.Background(), d, p, path); err != nil {
		t.Fatal(err)
	}
}

func TestLatePreviewPublishIsReconciled(t *testing.T) {
	env := setup(t)
	ctx := context.Background()
	token := env.login(t, "late@example.com")
	p := env.newProject(t, token, "late-site")
	env.connectRepo(t, p)
	keep := env.deployZip(t, token, p.ID, "preview", "keep")
	d := env.seed(t, p, domain.Deployment{Source: "github", Status: "publishing", Environment: "preview", Branch: "gone"})
	if status, out := env.push(t, "refs/heads/gone", "", true); status != 200 {
		t.Fatalf("branch delete = %d %v", status, out)
	}
	env.publishDirect(t, p, d)
	if err := env.srv.reconcilePreviews(ctx); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := env.site(t, d.SiteSlug(p)); code != 404 {
		t.Fatalf("deleted branch preview = %d", code)
	}
	if code, body, _ := env.site(t, keep.SiteSlug(p)); code != 200 || body != "keep" {
		t.Fatalf("live preview = %d %q", code, body)
	}
	p, _ = env.srv.Store.GetProject(ctx, p.ID)
	p.Status = "suspended"
	env.srv.Store.UpdateProject(ctx, p)
	if err := env.srv.reconcilePreviews(ctx); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := env.site(t, keep.SiteSlug(p)); code != 503 {
		t.Fatalf("suspended preview = %d", code)
	}
}

func TestPermanentDeleteSparesReclaimedSlug(t *testing.T) {
	env := setup(t)
	first := env.login(t, "first@example.com")
	second := env.login(t, "second@example.com")
	old := env.newProject(t, first, "contested")
	env.deployZip(t, first, old.ID, "production", "old")
	if status, _ := env.do(t, "DELETE", "/api/projects/"+old.ID, first, nil); status != 200 {
		t.Fatalf("soft delete = %d", status)
	}
	deleted, _ := env.srv.Store.GetProject(context.Background(), old.ID)
	if deleted.CurrentDeploymentID != "" {
		t.Fatal("soft delete kept the removed release as current")
	}
	taken := env.newProject(t, second, "contested")
	env.deployZip(t, second, taken.ID, "production", "new")
	if status, _ := env.do(t, "DELETE", "/api/projects/"+old.ID+"?permanent=true", first, nil); status != 200 {
		t.Fatalf("permanent delete = %d", status)
	}
	if code, body, _ := env.site(t, "contested"); code != 200 || body != "new" {
		t.Fatalf("new owner's site = %d %q", code, body)
	}
}

func TestOwnerCannotDeleteSuspendedProject(t *testing.T) {
	env := setup(t)
	token := env.login(t, "sus@example.com")
	p := env.newProject(t, token, "sus-site")
	env.deployZip(t, token, p.ID, "production", "x")
	if status, _ := env.do(t, "POST", "/api/admin/projects/"+p.ID+"/suspend", env.login(t, "admin@localhost"), nil); status != 200 {
		t.Fatalf("suspend = %d", status)
	}
	for _, query := range []string{"", "?permanent=true"} {
		if status, _ := env.do(t, "DELETE", "/api/projects/"+p.ID+query, token, nil); status != 422 {
			t.Fatalf("delete%s = %d", query, status)
		}
	}
	if stored, _ := env.srv.Store.GetProject(context.Background(), p.ID); stored.Status != "suspended" {
		t.Fatalf("status = %s", stored.Status)
	}
}
