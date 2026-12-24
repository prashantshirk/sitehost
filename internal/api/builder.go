package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/prashantshirk/sitehost/internal/auth"
	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/pubtoken"
)

// Builder callbacks: the central GitHub Actions workflow authenticates with a
// GitHub OIDC token (no stored platform secret in the builder repo). We verify
// issuer, audience, repository and workflow_ref before releasing anything.

type builderRequest struct {
	DeploymentID       string `json:"deployment_id"`
	ProjectSlug        string `json:"project_slug"`
	SourceType         string `json:"source_type"`
	RepositoryFullName string `json:"repository_full_name"`
	CommitSHA          string `json:"commit_sha"`
	InstallationID     int64  `json:"installation_id"`
	OutputSHA256       string `json:"output_sha256"`
	OutputBytes        int64  `json:"output_bytes"`
	Status             string `json:"status"`
	PrepareResult      string `json:"prepare_result"`
	BuildResult        string `json:"build_result"`
	LogTail            string `json:"log_tail"`
	ErrorSummary       string `json:"error_summary"`
}

func (s *Server) appendBuilderLogs(deploymentID, logTail string) {
	if logTail == "" {
		return
	}
	if len(logTail) > 32*1024 {
		logTail = logTail[len(logTail)-32*1024:]
	}
	lines := strings.Split(strings.ReplaceAll(logTail, "\r", ""), "\n")
	if len(lines) > 300 {
		lines = lines[len(lines)-300:]
	}
	for _, line := range lines {
		clean := strings.Map(func(r rune) rune {
			if r == '\t' || r >= 32 && r != 127 {
				return r
			}
			return -1
		}, line)
		if strings.TrimSpace(clean) != "" {
			s.logs.Append(deploymentID, clean)
		}
	}
}

func (s *Server) verifyBuilder(w http.ResponseWriter, r *http.Request) bool {
	if s.Cfg.GithubBuilderRepo == "" {
		// Fail closed: without a configured builder repo there is no
		// trustworthy OIDC identity to accept.
		writeErr(w, r, 503, "builder_not_configured", "central builder is not configured")
		return false
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		writeErr(w, r, 401, "unauthorized", "missing OIDC token")
		return false
	}
	claims, err := auth.VerifyOIDC(token, s.Cfg.OIDCAudience, s.Cfg.GithubBuilderRepo, s.GithubOIDCIssuer, nil)
	if err != nil {
		writeErr(w, r, 401, "unauthorized", "invalid OIDC token")
		return false
	}
	// Bind this OIDC token (jti) to one deployment: the same token may be
	// reused within its deployment (publish-token + complete) but never
	// replayed against a different deployment.
	if jti, _ := claims["jti"].(string); jti != "" {
		*r = *r.WithContext(context.WithValue(r.Context(), builderJTIKey{}, jti))
	}
	// workflow_ref must be exactly the builder workflow on main.
	if ref, _ := claims["workflow_ref"].(string); true {
		expected := s.Cfg.GithubBuilderRepo + "/.github/workflows/" + s.Cfg.GithubBuilderWorkflow + "@refs/heads/main"
		if ref != expected {
			writeErr(w, r, 403, "forbidden", "unexpected workflow_ref")
			return false
		}
	}
	return true
}

type builderJTIKey struct{}

func (s *Server) builderDeployment(w http.ResponseWriter, r *http.Request, req builderRequest) (*domain.Deployment, *domain.Project) {
	if jti, _ := r.Context().Value(builderJTIKey{}).(string); jti != "" {
		s.jtiMu.Lock()
		if s.jtiSeen == nil {
			s.jtiSeen = map[string]string{}
		}
		if len(s.jtiSeen) > 10000 {
			s.jtiSeen = map[string]string{}
		}
		if bound, ok := s.jtiSeen[jti]; ok && bound != req.DeploymentID {
			s.jtiMu.Unlock()
			writeErr(w, r, 403, "forbidden", "OIDC token already bound to another deployment")
			return nil, nil
		}
		s.jtiSeen[jti] = req.DeploymentID
		s.jtiMu.Unlock()
	}
	d, err := s.Store.GetDeployment(r.Context(), req.DeploymentID)
	if err != nil {
		writeErr(w, r, 404, "not_found", "deployment not found")
		return nil, nil
	}
	p, err := s.Store.GetProject(r.Context(), d.ProjectID)
	if err != nil {
		writeErr(w, r, 404, "not_found", "project not found")
		return nil, nil
	}
	if req.ProjectSlug != "" && req.ProjectSlug != p.Slug {
		writeErr(w, r, 403, "forbidden", "slug does not match deployment")
		return nil, nil
	}
	if d.Terminal() {
		writeErr(w, r, 409, "conflict", "deployment already finished")
		return nil, nil
	}
	return d, p
}

func (s *Server) handleBuilderPrepare(w http.ResponseWriter, r *http.Request) {
	if !s.verifyBuilder(w, r) {
		return
	}
	var req builderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	d, p := s.builderDeployment(w, r, req)
	if d == nil {
		return
	}
	if d.Status != "building" {
		writeErr(w, r, 409, "conflict", "deployment is not in building state")
		return
	}
	s.logs.Append(d.ID, "Builder prepare started")
	resp := map[string]any{"public_env": s.decryptedEnvMap(r.Context(), p.ID)}
	switch d.Source {
	case "zip":
		// Short-lived signed download URL served by this API.
		token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{
			Action: "source", Slug: p.Slug, DeploymentID: d.ID,
		}, 10*time.Minute)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		base := "https://" + r.Host
		if s.Cfg.IsLocal() {
			base = "http://" + r.Host
		}
		resp["download_url"] = fmt.Sprintf("%s/api/builder/source/%s?token=%s", base, d.ID, token)
	case "github":
		// Find the connected repo for this project and mint a token scoped to it.
		repos, _ := s.Store.ListRepositories(r.Context(), p.OwnerID)
		var target *domain.GithubRepository
		for _, candidate := range repos {
			if candidate.ProjectID == p.ID {
				target = candidate
			}
		}
		if target == nil {
			writeErr(w, r, 422, "validation", "no repository connected to this project")
			return
		}
		if req.RepositoryFullName != "" && req.RepositoryFullName != target.FullName {
			writeErr(w, r, 403, "forbidden", "repository does not match project")
			return
		}
		token, _, err := s.Github.InstallationToken(r.Context(), target.GithubInstallationID, []int64{target.GithubRepoID})
		if err != nil {
			writeErr(w, r, 502, "github_error", "could not mint installation token")
			return
		}
		resp["installation_token"] = token
		resp["repository_full_name"] = target.FullName
	default:
		writeErr(w, r, 422, "validation", "unsupported source type")
		return
	}
	writeJSON(w, 200, resp)
}

// handleBuilderSource serves the staged ZIP to the builder with a signed token.
func (s *Server) handleBuilderSource(w http.ResponseWriter, r *http.Request) {
	deploymentID := strings.TrimPrefix(r.URL.Path, "/api/builder/source/")
	claims, err := pubtoken.Verify(s.Cfg.PublisherHMACKey, r.URL.Query().Get("token"))
	if err != nil || claims.Action != "source" || claims.DeploymentID != deploymentID {
		writeErr(w, r, 401, "unauthorized", "invalid or expired source token")
		return
	}
	path := filepath.Join(s.Cfg.DataDir, "uploads", deploymentID+".zip")
	if _, err := os.Stat(path); err != nil {
		writeErr(w, r, 404, "not_found", "source no longer available")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	http.ServeFile(w, r, path)
}

func (s *Server) handleBuilderPublishToken(w http.ResponseWriter, r *http.Request) {
	if !s.verifyBuilder(w, r) {
		return
	}
	var req builderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	d, p := s.builderDeployment(w, r, req)
	if d == nil {
		return
	}
	if d.Status != "building" && d.Status != "publishing" {
		writeErr(w, r, 409, "conflict", "deployment cannot publish from state "+d.Status)
		return
	}
	// Hard account quota on the production path: projected storage after
	// adding this release (retention prunes later; be conservative).
	if req.OutputBytes <= 0 {
		writeErr(w, r, 422, "validation", "output_bytes is required")
		return
	}
	if req.OutputBytes > p.OutputLimit() {
		writeErr(w, r, 422, "quota_exceeded", "project output exceeds 100 MB")
		return
	}
	if reason := publishBlocked(p, d); reason != "" {
		s.failDeployment(r.Context(), d, p, reason)
		writeErr(w, r, 422, "validation", reason)
		return
	}
	{
		usage := s.usageFor(r, p.OwnerID)
		if usage.StorageBytes+req.OutputBytes > domain.MaxAccountStorage {
			s.failDeployment(r.Context(), d, p, "account storage limit reached (500 MB)")
			writeErr(w, r, 422, "quota_exceeded", "account storage limit reached (500 MB)")
			return
		}
	}
	s.setStatus(r.Context(), d, "publishing")
	if d.Status != "publishing" {
		writeErr(w, r, 409, "conflict", "deployment cannot publish from state "+d.Status)
		return
	}
	if req.OutputSHA256 == "" {
		writeErr(w, r, 422, "validation", "output_sha256 is required")
		return
	}
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{
		Action: "publish", Slug: d.SiteSlug(p), DeploymentID: d.ID, OutputSHA256: req.OutputSHA256,
	}, domain.PublishTimeout)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.logs.Append(d.ID, "Publish token issued to builder")
	writeJSON(w, 200, map[string]any{
		"publish_url":   strings.TrimRight(s.Cfg.PublisherURL, "/") + "/publish",
		"publish_token": token,
		"spa_fallback":  p.SPAFallback,
	})
}

func (s *Server) handleBuilderComplete(w http.ResponseWriter, r *http.Request) {
	if !s.verifyBuilder(w, r) {
		return
	}
	var req builderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	d, p := s.builderDeployment(w, r, req)
	if d == nil {
		return
	}
	if req.Status != "" && req.Status != "success" && req.Status != "published" {
		s.failDeployment(r.Context(), d, p, "builder reported status "+req.Status)
		writeJSON(w, 200, map[string]bool{"recorded": true})
		return
	}
	if d.Status != "publishing" {
		writeErr(w, r, 409, "conflict", "deployment has not published")
		return
	}
	// Publisher is the source of truth: verify the release is actually live
	// and read real storage accounting from it.
	storage, live := s.publisherSiteStorage(r, d.SiteSlug(p), d.ID)
	if !live {
		writeErr(w, r, 409, "conflict", "publisher does not have this release live")
		return
	}
	s.appendBuilderLogs(d.ID, req.LogTail)
	s.succeedDeployment(r.Context(), d, p, storage)
	writeJSON(w, 200, map[string]bool{"recorded": true})
}

func (s *Server) handleBuilderFailed(w http.ResponseWriter, r *http.Request) {
	if !s.verifyBuilder(w, r) {
		return
	}
	var req builderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	d, p := s.builderDeployment(w, r, req)
	if d == nil {
		return
	}
	if d.Status != "building" && d.Status != "publishing" {
		writeErr(w, r, 409, "conflict", "deployment is not in a builder state")
		return
	}
	s.appendBuilderLogs(d.ID, req.LogTail)
	reason := fmt.Sprintf("builder failed (prepare=%s build=%s status=%s)", req.PrepareResult, req.BuildResult, req.Status)
	if msg := strings.TrimSpace(req.ErrorSummary); msg != "" {
		if len(msg) > 500 {
			msg = msg[:500]
		}
		reason = msg
	}
	s.failDeployment(r.Context(), d, p, reason)
	writeJSON(w, 200, map[string]bool{"recorded": true})
}

// publisherSiteStorage queries the publisher for a site's total retained
// storage and whether the given deployment is the live release.
func (s *Server) publisherSiteStorage(r *http.Request, slug, deploymentID string) (int64, bool) {
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{Action: "admin"}, 2*time.Minute)
	if err != nil {
		return 0, false
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		strings.TrimRight(s.Cfg.PublisherURL, "/")+"/sites", nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("X-Publish-Token", token)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	var out struct {
		Sites []struct {
			Slug           string `json:"slug"`
			CurrentRelease string `json:"currentRelease"`
			StorageBytes   int64  `json:"storageBytes"`
		} `json:"sites"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&out) != nil {
		return 0, false
	}
	for _, site := range out.Sites {
		if site.Slug == slug {
			return site.StorageBytes, site.CurrentRelease == deploymentID
		}
	}
	return 0, false
}
