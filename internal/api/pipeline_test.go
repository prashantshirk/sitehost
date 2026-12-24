package api

// DEP-05: GitHub-source deployments travel the same queue and state
// machine as ZIP deployments: queued -> building (dispatch) -> publishing
// (builder publish-token) -> success (builder complete), ending with the
// site live on the publisher. GitHub API and OIDC JWKS are local mocks;
// no workflow is dispatched anywhere real.
//
// ARCH-08: a published site keeps serving from the publisher after the
// API (control plane) is shut down.

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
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

type builderEnv struct {
	srv        *Server
	st         *store.Memory
	api, pub   *httptest.Server
	project    *domain.Project
	dispatched chan map[string]any
	oidcToken  func(jti string) string
}

func newBuilderEnv(t *testing.T) *builderEnv {
	t.Helper()
	// Mock GitHub: workflow dispatch + installation token mint.
	dispatched := make(chan map[string]any, 1)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(r.URL.Path, "/dispatches"):
			var body map[string]any
			json.Unmarshal(raw, &body)
			dispatched <- body
			w.WriteHeader(http.StatusNoContent)
		case strings.Contains(r.URL.Path, "/access_tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{
				"token": "ghs_installation", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gh.Close)

	// Mock OIDC issuer with a local RSA key.
	oidcKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	oidc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/jwks" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "kid": "builder-key",
			"n": base64.RawURLEncoding.EncodeToString(oidcKey.PublicKey.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(oidcKey.PublicKey.E)).Bytes()),
		}}})
	}))
	t.Cleanup(oidc.Close)

	oidcToken := func(jti string) string {
		header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "builder-key", "typ": "JWT"})
		payload, _ := json.Marshal(map[string]any{
			"iss": oidc.URL, "aud": "sitehost-platform-api",
			"repository":   "owner/sitehost-builder",
			"workflow_ref": "owner/sitehost-builder/.github/workflows/build-and-publish.yml@refs/heads/main",
			"jti":          jti, "exp": time.Now().Add(time.Hour).Unix(),
		})
		input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
		digest := sha256.Sum256([]byte(input))
		sig, err := rsa.SignPKCS1v15(rand.Reader, oidcKey, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return input + "." + base64.RawURLEncoding.EncodeToString(sig)
	}

	// Publisher + production-mode API (dispatch path, not local builder).
	pubRoot := t.TempDir()
	pubSvc, err := publisher.New(pubRoot, "localhost", "test-hmac-key-0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := httptest.NewServer(pubSvc.Handler())
	t.Cleanup(pub.Close)

	appKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(appKey),
	}), 0o600)

	cfg := &config.Config{
		Env: "production", APIAddr: ":0", PublisherURL: pub.URL, Domain: "localhost",
		DataDir: t.TempDir(), PublisherHMACKey: "test-hmac-key-0123456789abcdef",
		EnvEncryptionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), WebDistDir: t.TempDir(),
		GithubAppID: "12345", GithubPrivateKeyPath: keyPath,
		GithubBuilderRepo: "owner/sitehost-builder", GithubBuilderWorkflow: "build-and-publish.yml",
		GithubBuilderToken: "builder-token", OIDCAudience: "sitehost-platform-api",
	}
	st := store.NewMemory()
	srv, err := New(cfg, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.Github.BaseURL = gh.URL
	srv.GithubOIDCIssuer = oidc.URL
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	srv.StartWorker(ctx)
	api := httptest.NewServer(srv.Handler())
	t.Cleanup(api.Close)

	now := time.Now().UTC()
	owner := &domain.Profile{ID: domain.NewID(), Email: "o@example.com", Role: "user", EmailVerified: true, CreatedAt: now, UpdatedAt: now}
	st.UpsertProfile(ctx, owner)
	project := &domain.Project{
		ID: domain.NewID(), OwnerID: owner.ID, Name: "GH Site", Slug: "gh-site",
		Framework: domain.FrameworkPlain, RootDir: ".", PackageManager: "npm",
		NodeVersion: "22", SPAFallback: true, Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	st.UpsertRepository(ctx, &domain.GithubRepository{
		ID: domain.NewID(), GithubInstallationID: 42, OwnerID: owner.ID,
		GithubRepoID: 1001, FullName: "owner/site", DefaultBranch: "main",
		ProductionBranch: "main", ProjectID: project.ID, CreatedAt: now,
	})
	return &builderEnv{srv: srv, st: st, api: api, pub: pub, project: project, dispatched: dispatched, oidcToken: oidcToken}
}

func TestGithubDeploymentSharedPipeline(t *testing.T) {
	env := newBuilderEnv(t)
	st, pub, project, dispatched, now := env.st, env.pub, env.project, env.dispatched, time.Now().UTC()
	ctx := context.Background()
	oidcToken := env.oidcToken("run-1")
	api := env.api

	dep := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "github", Status: "queued",
		CommitSHA: "abc123", Branch: "main", Framework: domain.FrameworkPlain,
		QueuedAt: now, CreatedAt: now,
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueJob(ctx, &domain.Job{ID: domain.NewID(), DeploymentID: dep.ID, State: "queued", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// Worker claims from the same FIFO queue and dispatches to the builder.
	select {
	case body := <-dispatched:
		inputs, _ := body["inputs"].(map[string]any)
		if inputs["deployment_id"] != dep.ID || inputs["source_type"] != "github" ||
			inputs["repository_full_name"] != "owner/site" {
			t.Fatalf("dispatch inputs = %v", inputs)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("builder was never dispatched")
	}
	// Deployment is building while the builder runs.
	deadline := time.Now().Add(10 * time.Second)
	for {
		current, _ := st.GetDeployment(ctx, dep.ID)
		if current.Status == "building" || time.Now().After(deadline) {
			if current.Status != "building" {
				t.Fatalf("status after dispatch = %s, want building", current.Status)
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	builderCall := func(path string, body map[string]any) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", api.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+oidcToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Prepare: scoped installation token for the connected repo.
	status, out := builderCall("/api/builder/prepare", map[string]any{
		"deployment_id": dep.ID, "project_slug": "gh-site",
		"source_type": "github", "repository_full_name": "owner/site",
	})
	if status != 200 || out["installation_token"] != "ghs_installation" {
		t.Fatalf("prepare = %d %v", status, out)
	}

	// Publish-token for the built artifact, then publish to the publisher
	// exactly as the workflow does.
	artifact := zipBytes(t, map[string]string{"index.html": "<h1>from github</h1>"})
	sum := sha256.Sum256(artifact)
	status, out = builderCall("/api/builder/publish-token", map[string]any{
		"deployment_id": dep.ID, "project_slug": "gh-site",
		"output_sha256": hex.EncodeToString(sum[:]), "output_bytes": len(artifact),
	})
	if status != 200 {
		t.Fatalf("publish-token = %d %v", status, out)
	}
	publishURL, _ := out["publish_url"].(string)
	publishToken, _ := out["publish_token"].(string)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "artifact.zip")
	part.Write(artifact)
	mw.WriteField("spaFallback", "true")
	mw.Close()
	req, _ := http.NewRequest("POST", publishURL, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Publish-Token", publishToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("publish = %d", resp.StatusCode)
	}

	// Complete: same terminal transition as a ZIP deployment.
	status, out = builderCall("/api/builder/complete", map[string]any{
		"deployment_id": dep.ID, "project_slug": "gh-site", "status": "success",
	})
	if status != 200 {
		t.Fatalf("complete = %d %v", status, out)
	}
	deadline = time.Now().Add(15 * time.Second)
	for {
		current, _ := st.GetDeployment(ctx, dep.ID)
		if current.Terminal() {
			if current.Status != "success" {
				t.Fatalf("final status = %s (%s)", current.Status, current.ErrorSummary)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("deployment stuck in %s", current.Status)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// Site is live on the publisher.
	serveReq, _ := http.NewRequest("GET", pub.URL+"/", nil)
	serveReq.Host = "gh-site.localhost"
	serveResp, err := http.DefaultClient.Do(serveReq)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(serveResp.Body)
	serveResp.Body.Close()
	if serveResp.StatusCode != 200 || !strings.Contains(string(body), "from github") {
		t.Fatalf("live site = %d %s", serveResp.StatusCode, body)
	}
}

func TestSiteServesAfterAPIOutage(t *testing.T) {
	env := setup(t)
	token := env.login(t, "arch08@example.com")
	status, project := env.do(t, "POST", "/api/projects", token, map[string]any{
		"name": "Survivor", "slug": "survivor", "framework": "plain",
	})
	if status != 201 {
		t.Fatalf("create project = %d %v", status, project)
	}
	status, dep := env.uploadZip(t, token, project["id"].(string),
		zipBytes(t, map[string]string{"index.html": "<h1>still up</h1>"}))
	if status != 201 && status != 202 {
		t.Fatalf("upload = %d %v", status, dep)
	}
	if final := env.waitDeployment(t, token, dep["id"].(string)); final["status"] != "success" {
		t.Fatalf("deployment = %v", final)
	}

	// Control plane dies. The publisher (VM1) must keep serving.
	env.api.Close()

	req, _ := http.NewRequest("GET", env.pub.URL+"/", nil)
	req.Host = "survivor.localhost"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("site unreachable after API outage: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "still up") {
		t.Fatalf("after outage = %d %s", resp.StatusCode, body)
	}
}

func TestDispatchBuilderResolvesEmptyCommitSHA(t *testing.T) {
	wantSHA := "0123456789abcdef0123456789abcdef01234567"
	dispatched := make(chan map[string]any, 1)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(r.URL.Path, "/access_tokens"):
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{
				"token": "ghs_installation", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
			})
		case r.URL.Path == "/repos/owner/site/commits/main":
			json.NewEncoder(w).Encode(map[string]string{"sha": wantSHA})
		case strings.Contains(r.URL.Path, "/dispatches"):
			var body map[string]any
			json.Unmarshal(raw, &body)
			dispatched <- body
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()

	appKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(appKey),
	}), 0o600)

	cfg := &config.Config{
		Env: "production", APIAddr: ":0", PublisherURL: "http://127.0.0.1:1", Domain: "localhost",
		DataDir: t.TempDir(), PublisherHMACKey: "test-hmac-key-0123456789abcdef",
		EnvEncryptionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), WebDistDir: t.TempDir(),
		GithubAppID: "12345", GithubPrivateKeyPath: keyPath,
		GithubBuilderRepo: "owner/sitehost-builder", GithubBuilderWorkflow: "build-and-publish.yml",
		GithubBuilderToken: "builder-token", OIDCAudience: "sitehost-platform-api",
	}
	st := store.NewMemory()
	srv, err := New(cfg, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.Github.BaseURL = gh.URL

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	now := time.Now().UTC()
	owner := &domain.Profile{ID: domain.NewID(), Email: "o@example.com", Role: "user", EmailVerified: true, CreatedAt: now, UpdatedAt: now}
	st.UpsertProfile(ctx, owner)
	project := &domain.Project{
		ID: domain.NewID(), OwnerID: owner.ID, Name: "GH Site", Slug: "gh-site-sha",
		Framework: domain.FrameworkPlain, RootDir: ".", PackageManager: "npm",
		NodeVersion: "22", SPAFallback: true, Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	st.UpsertRepository(ctx, &domain.GithubRepository{
		ID: domain.NewID(), GithubInstallationID: 42, OwnerID: owner.ID,
		GithubRepoID: 1001, FullName: "owner/site", DefaultBranch: "main",
		ProductionBranch: "main", ProjectID: project.ID, CreatedAt: now,
	})
	dep := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "github", Status: "queued",
		CommitSHA: "", Branch: "main", Framework: domain.FrameworkPlain,
		QueuedAt: now, CreatedAt: now,
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.dispatchBuilder(ctx, dep, project)
	}()

	select {
	case body := <-dispatched:
		cancel()
		inputs, _ := body["inputs"].(map[string]any)
		if inputs["commit_sha"] != wantSHA {
			t.Fatalf("dispatched commit_sha = %v, want %s", inputs["commit_sha"], wantSHA)
		}
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("builder was never dispatched")
	}
	<-done

	updated, err := st.GetDeployment(context.Background(), dep.ID)
	if err != nil || updated.CommitSHA != wantSHA {
		t.Fatalf("stored deployment CommitSHA = %q (err=%v), want %s", updated.CommitSHA, err, wantSHA)
	}
}
