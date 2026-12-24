package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/githubapp"
	"github.com/prashantshirk/sitehost/internal/pubtoken"
	"github.com/prashantshirk/sitehost/internal/ziputil"
)

// StartWorker runs the global FIFO deployment queue (concurrency 1).
func (s *Server) StartWorker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.reconcilePreviews(ctx); err != nil {
					s.log().Warn("preview reconciliation failed", "err", err)
				}
			}
		}
	}()
	go func() {
		if n, err := s.Store.RecoverStaleJobs(ctx); err == nil && n > 0 {
			s.log().Info("recovered stale jobs", "count", n)
		}
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		recoverTicker := time.NewTicker(time.Minute)
		defer recoverTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-recoverTicker.C:
				s.Store.RecoverStaleJobs(ctx)
			case <-ticker.C:
				job, err := s.Store.ClaimNextJob(ctx, s.workerID)
				if err != nil {
					continue
				}
				s.processJob(ctx, job)
			}
		}
	}()
}

func (s *Server) setStatus(ctx context.Context, d *domain.Deployment, status string, finalLine ...string) {
	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	// Reload authoritative state; terminal states are never overwritten.
	if current, err := s.Store.GetDeployment(ctx, d.ID); err == nil {
		if current.Terminal() {
			*d = *current
			return
		}
		d.Status = current.Status
		if current.Status == "queued" {
			d.CommitSHA, d.CommitMessage, d.CommitAuthor = current.CommitSHA, current.CommitMessage, current.CommitAuthor
		}
	}
	if d.Status != status && !domain.ValidTransition(d.Status, status) {
		s.log().Warn("invalid deployment transition rejected", "from", d.Status, "to", status, "deployment", d.ID)
		return
	}
	d.Status = status
	now := time.Now().UTC()
	if status == "building" && d.StartedAt == nil {
		d.StartedAt = &now
	}
	if d.Terminal() {
		d.FinishedAt = &now
	}
	for _, line := range finalLine {
		s.logs.Append(d.ID, line)
	}
	s.Store.UpdateDeployment(ctx, d)
}

func (s *Server) stopped(ctx context.Context, d *domain.Deployment) bool {
	if current, err := s.Store.GetDeployment(ctx, d.ID); err == nil && current.Terminal() {
		*d = *current
	}
	return d.Terminal()
}

func (s *Server) failDeployment(ctx context.Context, d *domain.Deployment, p *domain.Project, reason string) {
	if len(reason) > 1900 {
		reason = reason[:1900]
	}
	d.ErrorSummary = reason
	s.setStatus(ctx, d, "failed", "Deployment failed: "+reason)
	if d.Status != "failed" {
		return
	}
	if p != nil {
		title := "Deployment failed for "
		if d.IsPreview() {
			title = "Preview deployment failed for "
		}
		s.notify(ctx, p.OwnerID, "deployment_failed", title+p.Name, reason)
	}
	s.cleanupDeployment(ctx, d, p)
}

func (s *Server) succeedDeployment(ctx context.Context, d *domain.Deployment, p *domain.Project, storageBytes int64) {
	if d.OutputBytes == 0 {
		d.OutputBytes = storageBytes
	}
	fresh, err := s.Store.GetProject(ctx, d.ProjectID)
	gone := errors.Is(err, domain.ErrNotFound) || (err == nil && fresh.Status == "deleted")
	if gone || (d.IsPreview() && (err != nil || fresh.Status != "active")) {
		if derr := s.deleteSite(ctx, p, d.SiteSlug(p)); derr != nil {
			s.log().Error("could not remove a site published for an inactive project", "slug", d.SiteSlug(p), "err", derr)
		}
		s.failDeployment(ctx, d, p, "project is no longer active")
		return
	}
	d.ReleaseID = d.ID
	if d.Source == "rollback" || d.Source == "redeploy" {
		d.ReleaseID = d.TargetDeploymentID
	}
	if d.IsPreview() {
		s.prunePreviews(ctx, fresh, d.SiteSlug(fresh))
	}
	s.setStatus(ctx, d, "success", "Deployment succeeded")
	if d.Status != "success" {
		return
	}
	title := "Preview ready for "
	if !d.IsPreview() {
		title = "Deployment live for "
		if err == nil {
			fresh.StorageBytes = storageBytes
			fresh.CurrentDeploymentID = d.ReleaseID
			s.Store.UpdateProject(ctx, fresh)
		} else {
			s.log().Error("project not updated after deployment", "project", d.ProjectID, "err", err)
		}
	}
	s.notify(ctx, p.OwnerID, "deployment_success", title+p.Name, s.Cfg.ProjectURL(d.SiteSlug(p)))
	s.cleanupDeployment(ctx, d, p)
}

// cleanupDeployment removes staged ZIPs and enforces 10-log retention.
func (s *Server) cleanupDeployment(ctx context.Context, d *domain.Deployment, p *domain.Project) {
	if d.SourcePath != "" {
		os.Remove(d.SourcePath)
	}
	// Belt and braces: staged ZIP path is deterministic per deployment.
	os.Remove(filepath.Join(s.Cfg.DataDir, "uploads", d.ID+".zip"))
	if p == nil {
		return
	}
	deployments, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
	if err != nil {
		return
	}
	// deployments are newest-first; delete logs beyond the retention window.
	for i, old := range deployments {
		if i >= domain.LogsRetained {
			s.logs.Delete(old.ID)
		}
	}
}

func (s *Server) processJob(ctx context.Context, job *domain.Job) {
	d, err := s.Store.GetDeployment(ctx, job.DeploymentID)
	if err != nil {
		s.Store.FinishJob(ctx, job.ID, "failed")
		return
	}
	if d.Status != "queued" {
		// Cancelled after claim, or a recovered job for a finished
		// deployment: never reprocess.
		s.Store.FinishJob(ctx, job.ID, "cancelled")
		return
	}
	p, err := s.Store.GetProject(ctx, d.ProjectID)
	if err != nil {
		s.failDeployment(ctx, d, nil, "project no longer exists")
		s.Store.FinishJob(ctx, job.ID, "failed")
		return
	}
	if reason := publishBlocked(p, d); reason != "" {
		s.failDeployment(ctx, d, p, reason)
		s.Store.FinishJob(ctx, job.ID, "failed")
		return
	}
	defer func() {
		state := "done"
		if d.Status == "failed" {
			state = "failed"
		} else if d.Status == "cancelled" {
			state = "cancelled"
		}
		s.Store.FinishJob(ctx, job.ID, state)
	}()

	switch d.Source {
	case "rollback", "redeploy":
		s.setStatus(ctx, d, "building")
		s.logs.Append(d.ID, "Re-activating release "+d.TargetDeploymentID+" (no rebuild)")
		s.setStatus(ctx, d, "publishing")
		if d.Status != "publishing" {
			return
		}
		err := s.publisherCall(ctx, "rollback", p.Slug, d.TargetDeploymentID, false)
		if err != nil {
			s.failDeployment(ctx, d, p, "rollback failed: "+err.Error())
			return
		}
		target, _ := s.Store.GetDeployment(ctx, d.TargetDeploymentID)
		var bytes int64
		if target != nil {
			bytes = target.OutputBytes
		}
		s.succeedDeployment(ctx, d, p, bytes)
	case "zip":
		if s.Cfg.IsLocal() {
			s.localBuildAndPublish(ctx, d, p)
		} else {
			s.dispatchBuilder(ctx, d, p)
		}
	case "github":
		if s.Cfg.IsLocal() {
			s.setStatus(ctx, d, "building")
			if d.Terminal() {
				return
			}
			s.failDeployment(ctx, d, p, "GitHub builds run on the central builder (GitHub Actions) in production; local mode cannot fetch private repositories without a configured GitHub App. Upload a ZIP locally, or configure the builder for production.")
		} else {
			s.dispatchBuilder(ctx, d, p)
		}
	default:
		s.failDeployment(ctx, d, p, "unknown deployment source "+d.Source)
	}
}

// dispatchBuilder (production): enqueue on the central private builder repo
// and wait for its OIDC-authenticated callbacks. The queue slot is held so
// global concurrency stays 1. A stale-deployment sweeper bounds the wait.
func (s *Server) dispatchBuilder(ctx context.Context, d *domain.Deployment, p *domain.Project) {
	s.setStatus(ctx, d, "building")
	if d.Terminal() {
		return
	}
	if s.Cfg.GithubBuilderRepo == "" || s.Cfg.GithubBuilderToken == "" {
		s.failDeployment(ctx, d, p, "central builder is not configured (GITHUB_BUILDER_REPO / GITHUB_BUILDER_TOKEN)")
		return
	}
	repoFullName, installationID := "", ""
	var linkedRepo *domain.GithubRepository
	if repos, err := s.Store.ListRepositories(ctx, p.OwnerID); err == nil {
		for _, repo := range repos {
			if repo.ProjectID == p.ID {
				linkedRepo = repo
				repoFullName = repo.FullName
				installationID = fmt.Sprint(repo.GithubInstallationID)
				break
			}
		}
	}
	if d.Source == "github" {
		if linkedRepo == nil {
			s.failDeployment(ctx, d, p, "no GitHub repository connected to this project")
			return
		}
		if d.CommitSHA == "" {
			branch := d.Branch
			if branch == "" {
				branch = linkedRepo.ProductionBranch
			}
			if branch == "" {
				branch = linkedRepo.DefaultBranch
			}
			if branch == "" {
				branch = "main"
			}
			sha, err := s.Github.LatestCommitSHA(ctx, linkedRepo.GithubInstallationID, linkedRepo.GithubRepoID, linkedRepo.FullName, branch)
			if err != nil {
				s.failDeployment(ctx, d, p, "could not resolve latest commit SHA: "+err.Error())
				return
			}
			d.CommitSHA = sha
			if d.Branch == "" {
				d.Branch = branch
			}
			s.setStatus(ctx, d, "building")
			s.logs.Append(d.ID, "Resolved "+branch+" @ "+sha[:7])
		}
	}
	inputs := map[string]string{
		"deployment_id": d.ID, "project_slug": p.Slug, "source_type": d.Source,
		"framework": string(p.Framework), "root_dir": p.RootDir,
		"package_manager": p.PackageManager, "node_version": p.NodeVersion,
		"repository_full_name": repoFullName, "commit_sha": d.CommitSHA,
		"installation_id": installationID,
	}
	if s.stopped(ctx, d) {
		return
	}
	req := githubapp.BuildDispatch(s.Cfg.GithubBuilderRepo, s.Cfg.GithubBuilderWorkflow, "main", inputs)
	if err := s.Github.Dispatch(ctx, s.Cfg.GithubBuilderToken, req); err != nil {
		s.failDeployment(ctx, d, p, "builder dispatch failed: "+err.Error())
		return
	}
	s.logs.Append(d.ID, "Dispatched to central builder; waiting for build")
	deadline := time.Now().Add(domain.BuildTimeout + domain.PublishTimeout + 5*time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		current, err := s.Store.GetDeployment(ctx, d.ID)
		if err == nil && current.Terminal() {
			*d = *current
			return
		}
	}
	s.failDeployment(ctx, d, p, "builder timed out (no completion callback)")
}

// decryptedEnvMap returns plaintext public build vars for a project.
func (s *Server) decryptedEnvMap(ctx context.Context, projectID string) map[string]string {
	out := map[string]string{}
	vars, err := s.Store.ListEnvVars(ctx, projectID)
	if err != nil {
		return out
	}
	for _, v := range vars {
		if plain, err := s.Box.Decrypt(v.Ciphertext); err == nil {
			out[v.Key] = plain
		}
	}
	return out
}

// localBuildAndPublish is the LOCAL-ONLY builder adapter. It executes preset
// commands on this machine with a scrubbed environment so the ZIP flow can be
// verified end to end without GitHub Actions. Production never takes this path.
func (s *Server) localBuildAndPublish(ctx context.Context, d *domain.Deployment, p *domain.Project) {
	if !s.Cfg.IsLocal() {
		s.failDeployment(ctx, d, p, "local builder is disabled outside local environment")
		return
	}
	buildCtx, cancel := context.WithCancel(ctx)
	s.cancels.Store(d.ID, cancel)
	defer func() {
		s.cancels.Delete(d.ID)
		cancel()
	}()
	s.setStatus(ctx, d, "building")
	if d.Terminal() {
		return
	}
	workDir, err := os.MkdirTemp(filepath.Join(s.Cfg.DataDir, "tmp"), "build-*")
	if err != nil {
		s.failDeployment(ctx, d, p, "could not create build directory")
		return
	}
	defer os.RemoveAll(workDir)
	srcDir := filepath.Join(workDir, "src")
	s.logs.Append(d.ID, "Extracting ZIP")
	if _, err := ziputil.Extract(d.SourcePath, srcDir, ziputil.DefaultLimits()); err != nil {
		s.failDeployment(ctx, d, p, "invalid ZIP: "+err.Error())
		return
	}
	srcDir = stripSingleTopFolder(srcDir)
	buildRoot := filepath.Join(srcDir, p.RootDir)
	if _, err := os.Stat(buildRoot); err != nil {
		s.failDeployment(ctx, d, p, "root directory "+p.RootDir+" not found in ZIP")
		return
	}
	env := s.decryptedEnvMap(ctx, p.ID)
	outputDir, err := s.runPreset(buildCtx, d, p, buildRoot, env)
	if s.stopped(ctx, d) {
		return
	}
	if err != nil {
		s.failDeployment(ctx, d, p, err.Error())
		return
	}
	stats, err := ziputil.DirStats(outputDir)
	if err != nil {
		s.failDeployment(ctx, d, p, "output validation failed: "+err.Error())
		return
	}
	if stats.Files > domain.MaxZipFiles || stats.Bytes > p.OutputLimit() {
		s.failDeployment(ctx, d, p, fmt.Sprintf("output exceeds limits (%d files, %d bytes)", stats.Files, stats.Bytes))
		return
	}
	if _, err := os.Stat(filepath.Join(outputDir, "index.html")); err != nil {
		s.failDeployment(ctx, d, p, "build output has no index.html at its root")
		return
	}
	// Account quota including this output (replacing current storage).
	usage := s.usageForReq(ctx, p.OwnerID)
	if !d.IsPreview() {
		usage.StorageBytes -= p.StorageBytes
	}
	if usage.StorageBytes+stats.Bytes > domain.MaxAccountStorage {
		s.failDeployment(ctx, d, p, "account storage quota exceeded (500 MB)")
		return
	}
	s.setStatus(ctx, d, "publishing")
	if d.Status != "publishing" {
		return
	}
	artifactPath := filepath.Join(workDir, "artifact.zip")
	if _, err := ziputil.ZipDir(outputDir, artifactPath); err != nil {
		s.failDeployment(ctx, d, p, "could not package output: "+err.Error())
		return
	}
	fresh, err := s.Store.GetProject(ctx, p.ID)
	if err != nil {
		s.failDeployment(ctx, d, p, "project no longer exists")
		return
	}
	if reason := publishBlocked(fresh, d); reason != "" {
		s.failDeployment(ctx, d, p, reason)
		return
	}
	storageBytes, err := s.publishArtifact(ctx, d, p, artifactPath)
	if err != nil {
		s.failDeployment(ctx, d, p, "publish failed: "+err.Error())
		return
	}
	s.logs.Append(d.ID, fmt.Sprintf("Published %d files (%d bytes) to %s", stats.Files, stats.Bytes, s.Cfg.ProjectURL(d.SiteSlug(p))))
	if storageBytes <= 0 {
		storageBytes = stats.Bytes
	}
	// Project storage = total retained releases on the publisher.
	d.OutputBytes = stats.Bytes
	s.succeedDeployment(ctx, d, p, storageBytes)
}

func (s *Server) usageForReq(ctx context.Context, ownerID string) domain.Usage {
	projects, _ := s.Store.ListProjectsByOwner(ctx, ownerID)
	u := domain.Usage{}
	sites, sitesOK := s.publisherSites(ctx, siteListDeadline)
	for _, p := range projects {
		if p.Status != "deleted" {
			u.Projects++
			deps, _ := s.Store.ListDeploymentsByProject(ctx, p.ID)
			u.StorageBytes += p.StorageBytes + previewBytes(p, deps, sites, sitesOK)
		}
	}
	return u
}

func stripSingleTopFolder(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return dir
	}
	// Never strip a framework output directory (prebuilt dist/ ZIP).
	switch entries[0].Name() {
	case "dist", "build", "out", ".output":
		return dir
	}
	inner := filepath.Join(dir, entries[0].Name())
	// Only strip when the inner folder looks like a project root.
	for _, marker := range []string{"index.html", "package.json"} {
		if _, err := os.Stat(filepath.Join(inner, marker)); err == nil {
			return inner
		}
	}
	return dir
}

// runPreset executes the platform-defined preset. No arbitrary shell commands.
func (s *Server) runPreset(ctx context.Context, d *domain.Deployment, p *domain.Project, buildRoot string, env map[string]string) (string, error) {
	if p.Framework == domain.FrameworkPlain {
		s.logs.Append(d.ID, "Plain HTML/CSS/JS preset: no build step")
		return buildRoot, nil
	}
	outputDir := filepath.Join(buildRoot, p.Framework.OutputDir())
	if p.Framework == domain.FrameworkAngular {
		// Angular: dist/<app>/browser
		if matches, _ := filepath.Glob(filepath.Join(buildRoot, "dist", "*", "browser", "index.html")); len(matches) > 0 {
			return filepath.Dir(matches[0]), nil
		}
	}
	if _, err := os.Stat(filepath.Join(outputDir, "index.html")); err == nil {
		s.logs.Append(d.ID, "Prebuilt output found in ZIP; skipping build")
		return outputDir, nil
	}
	if _, err := os.Stat(filepath.Join(buildRoot, "package.json")); err != nil {
		return "", fmt.Errorf("framework preset %s requires package.json (or prebuilt %s/ in the ZIP)", p.Framework, p.Framework.OutputDir())
	}
	pm := p.PackageManager
	var installArgs, buildArgs []string
	switch pm {
	case "pnpm":
		installArgs = []string{"install", "--frozen-lockfile", "--prod=false"}
		buildArgs = []string{"run", "build"}
	case "yarn":
		installArgs = []string{"install", "--frozen-lockfile"}
		buildArgs = []string{"build"}
	default:
		pm = "npm"
		if _, err := os.Stat(filepath.Join(buildRoot, "package-lock.json")); err == nil {
			installArgs = []string{"ci", "--include=dev"}
		} else {
			installArgs = []string{"install", "--include=dev"}
		}
		buildArgs = []string{"run", "build"}
	}
	buildCtx, cancel := context.WithTimeout(ctx, domain.BuildTimeout)
	defer cancel()
	s.logs.Append(d.ID, fmt.Sprintf("Installing dependencies with %s (Node %s preset)", pm, p.NodeVersion))
	if err := s.runCommand(buildCtx, d, buildRoot, env, pm, installArgs...); err != nil {
		return "", fmt.Errorf("dependency install failed: %w", err)
	}
	s.logs.Append(d.ID, "Building with "+string(p.Framework)+" preset")
	if err := s.runCommand(buildCtx, d, buildRoot, env, pm, buildArgs...); err != nil {
		return "", fmt.Errorf("build failed: %w", err)
	}
	if p.Framework == domain.FrameworkAngular {
		if matches, _ := filepath.Glob(filepath.Join(buildRoot, "dist", "*", "browser", "index.html")); len(matches) > 0 {
			return filepath.Dir(matches[0]), nil
		}
	}
	if _, err := os.Stat(filepath.Join(outputDir, "index.html")); err != nil {
		return "", fmt.Errorf("build finished but %s/index.html was not produced", p.Framework.OutputDir())
	}
	return outputDir, nil
}

func (s *Server) runCommand(ctx context.Context, d *domain.Deployment, dir string, env map[string]string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	// Scrubbed environment: no platform secrets reach customer build scripts.
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dir,
		"CI=true",
		"NODE_ENV=production",
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	known := []string{s.Cfg.PublisherHMACKey, s.Cfg.SupabaseJWTSecret, s.Cfg.GithubBuilderToken}
	// Env values are public build vars, but a build script echoing one must
	// not persist it into deployment logs.
	for _, v := range env {
		known = append(known, v)
	}
	done := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			s.logs.Append(d.ID, scanner.Text(), known...)
		}
		close(done)
	}()
	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			s.logs.Append(d.ID, scanner.Text(), known...)
		}
	}()
	err = cmd.Wait()
	<-done
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("timed out after %s", domain.BuildTimeout)
	}
	return err
}

func (s *Server) publishArtifact(ctx context.Context, d *domain.Deployment, p *domain.Project, artifactPath string) (int64, error) {
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{
		Action: "publish", Slug: d.SiteSlug(p), DeploymentID: d.ID,
	}, domain.PublishTimeout)
	if err != nil {
		return 0, err
	}
	file, err := os.Open(artifactPath)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "artifact.zip")
	if err != nil {
		return 0, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return 0, err
	}
	writer.WriteField("spaFallback", fmt.Sprint(p.SPAFallback))
	writer.Close()
	publishCtx, cancel := context.WithTimeout(ctx, domain.PublishTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(publishCtx, http.MethodPost,
		strings.TrimRight(s.Cfg.PublisherURL, "/")+"/publish", &body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Publish-Token", token)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return 0, fmt.Errorf("publisher unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return 0, fmt.Errorf("publisher returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		StorageBytes int64 `json:"storageBytes"`
	}
	json.Unmarshal(raw, &out)
	return out.StorageBytes, nil
}
