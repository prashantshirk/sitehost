package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/prashantshirk/sitehost/internal/auth"
	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/githubapp"
	"github.com/prashantshirk/sitehost/internal/pubtoken"
	"github.com/prashantshirk/sitehost/internal/ziputil"
)

func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.IsLocal() {
		writeErr(w, r, 404, "not_found", "dev login is disabled outside local environment")
		return
	}
	var req struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if !strings.Contains(req.Email, "@") {
		writeErr(w, r, 422, "validation", "a valid email is required")
		return
	}
	if req.Name == "" {
		req.Name = strings.Split(req.Email, "@")[0]
	}
	// Stable local user id per email so projects persist across dev logins
	// within one server run.
	profile, err := s.Store.GetProfileByEmail(r.Context(), req.Email)
	id := ""
	if err == nil {
		id = profile.ID
	} else {
		id = domain.NewID()
	}
	role := "user"
	if s.Cfg.IsAdminEmail(req.Email) || req.Email == "admin@localhost" {
		role = "admin"
	}
	p := &domain.Profile{ID: id, Email: req.Email, Name: req.Name, Role: role, EmailVerified: true, CreatedAt: time.Now().UTC()}
	if err := s.Store.UpsertProfile(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	token, err := auth.MintDevToken(s.Cfg.DevAuthSecret, id, req.Email, req.Name, 7*24*time.Hour)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	stored, _ := s.Store.GetProfile(r.Context(), id)
	writeJSON(w, 200, map[string]any{"token": token, "user": stored})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, profileFrom(r))
}

func (s *Server) handleDeleteMe(w http.ResponseWriter, r *http.Request) {
	p := profileFrom(r)
	now := time.Now().UTC()
	p.DeletedAt = &now
	// Soft delete: pause hosted projects, keep data for manual permanent deletion.
	projects, _ := s.Store.ListProjectsByOwner(r.Context(), p.ID)
	for _, proj := range projects {
		if proj.Status == "active" {
			proj.Status = "paused"
			s.Store.UpdateProject(r.Context(), proj)
			s.publisherCall(r, "pause", proj.Slug, "", nil)
		}
	}
	s.Store.UpsertProfile(r.Context(), p)
	s.audit(r.Context(), p.ID, "account.soft_delete", "profile", p.ID)
	writeJSON(w, 200, map[string]bool{"deleted": true})
}

func (s *Server) usageFor(r *http.Request, ownerID string) domain.Usage {
	projects, _ := s.Store.ListProjectsByOwner(r.Context(), ownerID)
	u := domain.Usage{ProjectsLimit: domain.MaxProjectsPerAccount, StorageLimitBytes: domain.MaxAccountStorage}
	for _, p := range projects {
		if p.Status != "deleted" {
			u.Projects++
			u.StorageBytes += p.StorageBytes
		}
	}
	for _, p := range projects {
		if deps, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID); err == nil {
			u.DeploymentsTotal += len(deps)
		}
	}
	u.QueuedJobs, _ = s.Store.QueuedCount(r.Context())
	return u
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.usageFor(r, profileFrom(r).ID))
}

func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListNotifications(r.Context(), profileFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, list)
}

func (s *Server) handleNotificationRead(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.MarkNotificationRead(r.Context(), profileFrom(r).ID, chi.URLParam(r, "id")); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"read": true})
}

func (s *Server) decorate(p *domain.Project) *domain.Project {
	p.ProductionURL = s.Cfg.ProjectURL(p.Slug)
	return p
}

// ownedProject loads a project and enforces ownership (admins may view).
func (s *Server) ownedProject(w http.ResponseWriter, r *http.Request, id string) *domain.Project {
	p, err := s.Store.GetProject(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return nil
	}
	me := profileFrom(r)
	if p.OwnerID != me.ID && me.Role != "admin" {
		// 404 rather than 403: don't confirm other tenants' project IDs exist.
		writeErr(w, r, 404, "not_found", "project not found")
		return nil
	}
	return s.decorate(p)
}

// ownedProjectWrite is ownedProject without the admin read allowance:
// admins inspect via /api/admin, they don't mutate other tenants' projects.
func (s *Server) ownedProjectWrite(w http.ResponseWriter, r *http.Request, id string) *domain.Project {
	p := s.ownedProject(w, r, id)
	if p == nil {
		return nil
	}
	if p.OwnerID != profileFrom(r).ID {
		writeErr(w, r, 404, "not_found", "project not found")
		return nil
	}
	return p
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.Store.ListProjectsByOwner(r.Context(), profileFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, p := range projects {
		s.decorate(p)
	}
	writeJSON(w, 200, projects)
}

type projectRequest struct {
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	Framework      string `json:"framework"`
	RootDir        string `json:"rootDir"`
	PackageManager string `json:"packageManager"`
	NodeVersion    string `json:"nodeVersion"`
	SPAFallback    *bool  `json:"spaFallback"`
}

func validateProjectRequest(req *projectRequest) error {
	if strings.TrimSpace(req.Name) == "" || len(req.Name) > 100 {
		return fmt.Errorf("%w: name is required (max 100 chars)", domain.ErrValidation)
	}
	if req.Slug == "" {
		req.Slug = domain.Slugify(req.Name)
	}
	if err := domain.ValidateSlug(req.Slug); err != nil {
		return err
	}
	if req.Framework == "" {
		req.Framework = string(domain.FrameworkPlain)
	}
	if !domain.Framework(req.Framework).Valid() {
		return fmt.Errorf("%w: unsupported framework preset %q", domain.ErrValidation, req.Framework)
	}
	if req.PackageManager == "" {
		req.PackageManager = "npm"
	}
	if req.PackageManager != "npm" && req.PackageManager != "pnpm" && req.PackageManager != "yarn" {
		return fmt.Errorf("%w: packageManager must be npm, pnpm or yarn", domain.ErrValidation)
	}
	if req.NodeVersion == "" {
		req.NodeVersion = "22"
	}
	if req.NodeVersion != "20" && req.NodeVersion != "22" {
		return fmt.Errorf("%w: nodeVersion must be 20 or 22", domain.ErrValidation)
	}
	if req.RootDir == "" {
		req.RootDir = "."
	}
	clean := filepath.Clean(req.RootDir)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return fmt.Errorf("%w: rootDir must stay inside the project", domain.ErrValidation)
	}
	req.RootDir = clean
	return nil
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req projectRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := validateProjectRequest(&req); err != nil {
		s.fail(w, r, err)
		return
	}
	me := profileFrom(r)
	usage := s.usageFor(r, me.ID)
	if usage.Projects >= domain.MaxProjectsPerAccount {
		writeErr(w, r, 422, "quota_exceeded", fmt.Sprintf("project limit reached (%d per account)", domain.MaxProjectsPerAccount))
		return
	}
	spa := true
	if req.SPAFallback != nil {
		spa = *req.SPAFallback
	}
	p := &domain.Project{
		ID: domain.NewID(), OwnerID: me.ID, Name: req.Name, Slug: req.Slug,
		Framework: domain.Framework(req.Framework), RootDir: req.RootDir,
		PackageManager: req.PackageManager, NodeVersion: req.NodeVersion,
		SPAFallback: spa, Status: "active", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := s.Store.CreateProject(r.Context(), p); err != nil {
		if err == domain.ErrConflict {
			writeErr(w, r, 409, "slug_taken", "that slug is already taken")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.audit(r.Context(), me.ID, "project.create", "project", p.ID)
	writeJSON(w, 201, s.decorate(p))
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	if p := s.ownedProject(w, r, chi.URLParam(r, "id")); p != nil {
		writeJSON(w, 200, p)
	}
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	var req projectRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	// Slug is immutable initially (architecture decision).
	req.Slug = p.Slug
	if req.Name == "" {
		req.Name = p.Name
	}
	if req.Framework == "" {
		req.Framework = string(p.Framework)
	}
	if req.PackageManager == "" {
		req.PackageManager = p.PackageManager
	}
	if req.NodeVersion == "" {
		req.NodeVersion = p.NodeVersion
	}
	if req.RootDir == "" {
		req.RootDir = p.RootDir
	}
	if err := validateProjectRequest(&req); err != nil {
		s.fail(w, r, err)
		return
	}
	p.Name, p.Framework, p.RootDir = req.Name, domain.Framework(req.Framework), req.RootDir
	p.PackageManager, p.NodeVersion = req.PackageManager, req.NodeVersion
	if req.SPAFallback != nil {
		p.SPAFallback = *req.SPAFallback
	}
	if err := s.Store.UpdateProject(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, s.decorate(p))
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	permanent := r.URL.Query().Get("permanent") == "true"
	if permanent {
		// Manual permanent deletion: only from soft-deleted state.
		if p.Status != "deleted" {
			writeErr(w, r, 422, "validation", "soft-delete the project first, then permanently delete")
			return
		}
		if err := s.publisherCall(r, "delete", p.Slug, "", map[string]any{"slug": p.Slug, "permanent": true}); err != nil {
			writeErr(w, r, 502, "publisher_error", "publisher could not delete the site; nothing was deleted")
			return
		}
		s.Store.DeleteProjectRow(r.Context(), p.ID)
		s.audit(r.Context(), profileFrom(r).ID, "project.delete_permanent", "project", p.ID)
		writeJSON(w, 200, map[string]bool{"deleted": true, "permanent": true})
		return
	}
	if err := s.publisherCall(r, "pause", p.Slug, "", nil); err != nil {
		writeErr(w, r, 502, "publisher_error", "publisher could not pause the site; project unchanged")
		return
	}
	now := time.Now().UTC()
	p.Status = "deleted"
	p.DeletedAt = &now
	s.Store.UpdateProject(r.Context(), p)
	s.audit(r.Context(), profileFrom(r).ID, "project.soft_delete", "project", p.ID)
	writeJSON(w, 200, s.decorate(p))
}

func (s *Server) handleRestoreProject(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	if p.Status != "deleted" {
		writeErr(w, r, 422, "validation", "project is not deleted")
		return
	}
	p.Status = "paused" // restore paused; owner resumes explicitly
	p.DeletedAt = nil
	s.Store.UpdateProject(r.Context(), p)
	writeJSON(w, 200, s.decorate(p))
}

func (s *Server) handlePauseResume(pause bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
		if p == nil {
			return
		}
		if p.Status == "deleted" || p.Status == "suspended" {
			writeErr(w, r, 422, "validation", "project cannot change pause state now")
			return
		}
		action := "resume"
		newStatus := "active"
		if pause {
			action = "pause"
			newStatus = "paused"
		}
		if err := s.publisherCall(r, action, p.Slug, "", nil); err != nil {
			writeErr(w, r, 502, "publisher_error", "publisher unreachable; project state unchanged")
			return
		}
		p.Status = newStatus
		s.Store.UpdateProject(r.Context(), p)
		writeJSON(w, 200, s.decorate(p))
	}
}

// publisherCall sends a signed control request to the publisher service.
func (s *Server) publisherCall(r *http.Request, action, slug, deploymentID string, body map[string]any) error {
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{
		Action: action, Slug: slug, DeploymentID: deploymentID,
	}, 5*time.Minute)
	if err != nil {
		return err
	}
	if body == nil {
		body = map[string]any{"slug": slug, "deploymentId": deploymentID}
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost,
		strings.TrimRight(s.Cfg.PublisherURL, "/")+"/"+action, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Publish-Token", token)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("publisher %s returned %d", action, resp.StatusCode)
	}
	return nil
}

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProject(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	list, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, list)
}

// enqueueDeployment creates deployment + FIFO job after quota/status checks.
func (s *Server) enqueueDeployment(w http.ResponseWriter, r *http.Request, p *domain.Project, d *domain.Deployment) bool {
	me := profileFrom(r)
	if me != nil && !me.EmailVerified {
		writeErr(w, r, 403, "email_unverified", "verify your email before deploying")
		return false
	}
	if p.Status == "deleted" || p.Status == "suspended" {
		writeErr(w, r, 422, "validation", "project is "+p.Status)
		return false
	}
	// Queue abuse caps: global concurrency is 1, so bound queued work.
	queuedProject, queuedAccount := 0, 0
	if projects, err := s.Store.ListProjectsByOwner(r.Context(), p.OwnerID); err == nil {
		for _, proj := range projects {
			if deps, err := s.Store.ListDeploymentsByProject(r.Context(), proj.ID); err == nil {
				for _, dep := range deps {
					if dep.Status == "queued" || dep.Status == "building" || dep.Status == "publishing" {
						queuedAccount++
						if proj.ID == p.ID {
							queuedProject++
						}
					}
				}
			}
		}
	}
	if queuedProject >= 2 || queuedAccount >= 5 {
		writeErr(w, r, 429, "queue_full", "too many queued deployments; wait for current ones to finish")
		return false
	}
	usage := s.usageFor(r, p.OwnerID)
	if usage.StorageBytes >= domain.MaxAccountStorage {
		writeErr(w, r, 422, "quota_exceeded", "account storage limit reached (500 MB)")
		return false
	}
	now := time.Now().UTC()
	d.ID = domain.NewID()
	d.ProjectID = p.ID
	d.Status = "queued"
	d.Framework = p.Framework
	d.QueuedAt = now
	d.CreatedAt = now
	if err := s.Store.CreateDeployment(r.Context(), d); err != nil {
		s.fail(w, r, err)
		return false
	}
	job := &domain.Job{ID: domain.NewID(), DeploymentID: d.ID, State: "queued", CreatedAt: now}
	if err := s.Store.EnqueueJob(r.Context(), job); err != nil {
		s.fail(w, r, err)
		return false
	}
	s.logs.Append(d.ID, "Deployment queued ("+d.Source+") for "+p.Slug)
	return true
}

func (s *Server) handleCreateDeployment(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "application/json") {
		// GitHub-source deployment.
		var req struct {
			RepositoryID string `json:"repositoryId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		repo, err := s.Store.GetRepository(r.Context(), req.RepositoryID)
		if err != nil || repo.OwnerID != profileFrom(r).ID {
			writeErr(w, r, 404, "not_found", "repository not found")
			return
		}
		repo.ProjectID = p.ID
		s.Store.UpsertRepository(r.Context(), repo)
		p.GithubRepoID, p.GithubRepoFullName, p.ProductionBranch = repo.ID, repo.FullName, repo.ProductionBranch
		d := &domain.Deployment{Source: "github", Branch: repo.ProductionBranch}
		if s.enqueueDeployment(w, r, p, d) {
			writeJSON(w, 202, d)
		}
		return
	}
	// ZIP upload.
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxZipCompressedBytes+(2<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, r, 413, "too_large", "ZIP must be at most 25 MB")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, r, 400, "bad_request", "missing ZIP file field")
		return
	}
	defer file.Close()
	if header.Size > domain.MaxZipCompressedBytes {
		writeErr(w, r, 413, "too_large", "ZIP must be at most 25 MB")
		return
	}
	// Stage first under a temp name; final path needs the deployment ID,
	// which enqueue assigns. Validate before enqueueing anything.
	tmpPath := filepath.Join(s.Cfg.DataDir, "uploads", "upload-"+domain.NewID()+".zip")
	out, err := os.Create(tmpPath)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	written, err := io.Copy(out, io.LimitReader(file, domain.MaxZipCompressedBytes+1))
	out.Close()
	if err != nil || written > domain.MaxZipCompressedBytes {
		os.Remove(tmpPath)
		writeErr(w, r, 413, "too_large", "ZIP must be at most 25 MB")
		return
	}
	if _, err := ziputil.Validate(tmpPath, ziputil.DefaultLimits()); err != nil {
		os.Remove(tmpPath)
		writeErr(w, r, 422, "invalid_zip", err.Error())
		return
	}
	d := &domain.Deployment{Source: "zip", SourcePath: tmpPath}
	if !s.enqueueDeployment(w, r, p, d) {
		os.Remove(tmpPath)
		return
	}
	// Rename staged upload to deployment-scoped path and persist it.
	finalPath := filepath.Join(s.Cfg.DataDir, "uploads", d.ID+".zip")
	if err := os.Rename(tmpPath, finalPath); err == nil {
		d.SourcePath = finalPath
		s.Store.UpdateDeployment(r.Context(), d)
	}
	writeJSON(w, 202, d)
}

func (s *Server) ownedDeployment(w http.ResponseWriter, r *http.Request, id string) (*domain.Deployment, *domain.Project) {
	d, err := s.Store.GetDeployment(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return nil, nil
	}
	p := s.ownedProject(w, r, d.ProjectID)
	if p == nil {
		return nil, nil
	}
	return d, p
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	if d, _ := s.ownedDeployment(w, r, chi.URLParam(r, "id")); d != nil {
		writeJSON(w, 200, d)
	}
}

func (s *Server) handleDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	d, _ := s.ownedDeployment(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	writeJSON(w, 200, map[string]any{"lines": s.logs.Lines(d.ID)})
}

func (s *Server) handleDeploymentLogStream(w http.ResponseWriter, r *http.Request) {
	d, _ := s.ownedDeployment(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, r, 500, "internal", "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := s.logs.Subscribe(d.ID)
	defer s.logs.Unsubscribe(d.ID, ch)
	for _, line := range s.logs.Lines(d.ID) {
		raw, _ := json.Marshal(map[string]string{"line": line})
		fmt.Fprintf(w, "data: %s\n\n", raw)
	}
	flusher.Flush()
	if d.Terminal() {
		fmt.Fprintf(w, "event: done\ndata: {\"status\":%q}\n\n", d.Status)
		flusher.Flush()
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case line := <-ch:
			raw, _ := json.Marshal(map[string]string{"line": line})
			fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
		case <-ticker.C:
			current, err := s.Store.GetDeployment(r.Context(), d.ID)
			if err == nil && current.Terminal() {
				fmt.Fprintf(w, "event: done\ndata: {\"status\":%q}\n\n", current.Status)
				flusher.Flush()
				return
			}
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleRedeploy(w http.ResponseWriter, r *http.Request) {
	d, p := s.ownedDeployment(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	var next *domain.Deployment
	if d.Source == "github" {
		next = &domain.Deployment{Source: "github", Branch: d.Branch, CommitSHA: d.CommitSHA}
	} else if d.Status == "success" {
		// ZIP source is deleted after deploy; redeploy re-activates the release.
		next = &domain.Deployment{Source: "redeploy", TargetDeploymentID: d.ID}
	} else {
		writeErr(w, r, 422, "validation", "only a successful deployment or a GitHub deployment can be redeployed; upload the ZIP again")
		return
	}
	if s.enqueueDeployment(w, r, p, next) {
		writeJSON(w, 202, next)
	}
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	d, p := s.ownedDeployment(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	if d.Status != "success" {
		writeErr(w, r, 422, "validation", "can only roll back to a successful deployment")
		return
	}
	next := &domain.Deployment{Source: "rollback", TargetDeploymentID: d.ID}
	if s.enqueueDeployment(w, r, p, next) {
		writeJSON(w, 202, next)
	}
}

func (s *Server) handleCancelDeployment(w http.ResponseWriter, r *http.Request) {
	d, _ := s.ownedDeployment(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	if d.Status != "queued" {
		writeErr(w, r, 422, "validation", "only queued deployments can be cancelled")
		return
	}
	s.Store.CancelQueuedJob(r.Context(), d.ID)
	now := time.Now().UTC()
	d.Status = "cancelled"
	d.FinishedAt = &now
	s.Store.UpdateDeployment(r.Context(), d)
	s.logs.Append(d.ID, "Deployment cancelled")
	writeJSON(w, 200, d)
}

// --- Env vars (public build-time values, encrypted at rest, masked in API) ---

func (s *Server) handleListEnv(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	vars, err := s.Store.ListEnvVars(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, v := range vars {
		out = append(out, map[string]any{"key": v.Key, "masked": "••••••••", "updatedAt": v.UpdatedAt})
	}
	writeJSON(w, 200, out)
}

func (s *Server) handlePutEnv(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := domain.ValidateEnvKey(req.Key); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(req.Value) > 4096 {
		writeErr(w, r, 422, "validation", "value too long")
		return
	}
	ciphertext, err := s.Box.Encrypt(req.Value)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := &domain.EnvVar{ID: domain.NewID(), ProjectID: p.ID, Key: req.Key, Ciphertext: ciphertext, CreatedAt: time.Now().UTC()}
	if err := s.Store.UpsertEnvVar(r.Context(), v); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"key": req.Key, "masked": "••••••••"})
}

func (s *Server) handleDeleteEnv(w http.ResponseWriter, r *http.Request) {
	p := s.ownedProjectWrite(w, r, chi.URLParam(r, "id"))
	if p == nil {
		return
	}
	key := chi.URLParam(r, "key")
	if key == "" {
		key = r.URL.Query().Get("key")
	}
	s.Store.DeleteEnvVar(r.Context(), p.ID, key)
	writeJSON(w, 200, map[string]bool{"deleted": true})
}

// --- GitHub ---

func (s *Server) handleGithubStatus(w http.ResponseWriter, r *http.Request) {
	configured := s.Github.Configured()
	installURL := ""
	if configured && s.Cfg.GithubAppSlug != "" {
		// Signed state bound to this user; GitHub echoes it to the app's
		// Setup URL with installation_id, proving this user installed it.
		state, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{
			Action: "github-install", Slug: profileFrom(r).ID,
		}, time.Hour)
		if err == nil {
			installURL = "https://github.com/apps/" + s.Cfg.GithubAppSlug + "/installations/new?state=" + state
		}
	}
	installations, _ := s.Store.ListInstallations(r.Context(), profileFrom(r).ID)
	writeJSON(w, 200, map[string]any{
		"configured": configured, "installUrl": installURL,
		"installations": installations,
	})
}

func (s *Server) handleCreateInstallation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		InstallationID int64  `json:"installationId"`
		AccountLogin   string `json:"accountLogin"`
		State          string `json:"state"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.InstallationID <= 0 {
		writeErr(w, r, 422, "validation", "installationId is required")
		return
	}
	if !s.Cfg.IsLocal() {
		claims, err := pubtoken.Verify(s.Cfg.PublisherHMACKey, req.State)
		if err != nil || claims.Action != "github-install" || claims.Slug != profileFrom(r).ID {
			writeErr(w, r, 403, "forbidden", "install the GitHub App from the dashboard link so ownership can be verified")
			return
		}
	}
	if s.Github.Configured() {
		login, err := s.Github.GetInstallation(r.Context(), req.InstallationID)
		if err != nil {
			writeErr(w, r, 422, "validation", "GitHub installation could not be verified")
			return
		}
		req.AccountLogin = login
	}
	inst := &domain.GithubInstallation{
		ID: domain.NewID(), OwnerID: profileFrom(r).ID,
		InstallationID: req.InstallationID, AccountLogin: req.AccountLogin,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.Store.UpsertInstallation(r.Context(), inst); err != nil {
		s.fail(w, r, err)
		return
	}
	// Best effort: sync repositories when the GitHub App is configured.
	if s.Github.Configured() {
		if repos, err := s.Github.ListInstallationRepos(r.Context(), req.InstallationID); err == nil {
			for _, repo := range repos {
				s.Store.UpsertRepository(r.Context(), &domain.GithubRepository{
					ID: domain.NewID(), InstallationID: inst.ID, GithubInstallationID: req.InstallationID,
					OwnerID: profileFrom(r).ID, GithubRepoID: repo.ID, FullName: repo.FullName,
					DefaultBranch: repo.DefaultBranch, ProductionBranch: repo.DefaultBranch,
					CreatedAt: time.Now().UTC(),
				})
			}
		} else {
			s.log().Warn("github repo sync failed", "err", err)
		}
	}
	writeJSON(w, 201, inst)
}

func (s *Server) handleListRepositories(w http.ResponseWriter, r *http.Request) {
	repos, err := s.Store.ListRepositories(r.Context(), profileFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, repos)
}

func (s *Server) handleCreateRepository(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RepositoryID     string `json:"repositoryId"`
		InstallationID   string `json:"installationId"`
		GithubRepoID     int64  `json:"githubRepoId"`
		FullName         string `json:"fullName"`
		DefaultBranch    string `json:"defaultBranch"`
		ProductionBranch string `json:"productionBranch"`
		ProjectID        string `json:"projectId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.RepositoryID != "" {
		// Link an already-synced repository to a project.
		repo, err := s.Store.GetRepository(r.Context(), req.RepositoryID)
		if err != nil || repo.OwnerID != profileFrom(r).ID {
			writeErr(w, r, 404, "not_found", "repository not found")
			return
		}
		if req.ProjectID != "" {
			if proj := s.ownedProject(w, r, req.ProjectID); proj == nil {
				return
			}
			repo.ProjectID = req.ProjectID
		}
		if req.ProductionBranch != "" {
			repo.ProductionBranch = req.ProductionBranch
		}
		if err := s.Store.UpsertRepository(r.Context(), repo); err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, 200, repo)
		return
	}
	inst, err := s.Store.GetInstallation(r.Context(), req.InstallationID)
	if err != nil || inst.OwnerID != profileFrom(r).ID {
		writeErr(w, r, 404, "not_found", "installation not found")
		return
	}
	if req.ProductionBranch == "" {
		req.ProductionBranch = req.DefaultBranch
	}
	if req.ProductionBranch == "" {
		req.ProductionBranch = "main"
	}
	repo := &domain.GithubRepository{
		ID: domain.NewID(), InstallationID: inst.ID, GithubInstallationID: inst.InstallationID,
		OwnerID: profileFrom(r).ID, GithubRepoID: req.GithubRepoID, FullName: req.FullName,
		DefaultBranch: req.DefaultBranch, ProductionBranch: req.ProductionBranch,
		ProjectID: req.ProjectID, CreatedAt: time.Now().UTC(),
	}
	if err := s.Store.UpsertRepository(r.Context(), repo); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 201, repo)
}

func (s *Server) handleGithubWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 5<<20))
	if err != nil {
		writeErr(w, r, 400, "bad_request", "could not read body")
		return
	}
	if !githubapp.VerifyWebhook(s.Cfg.GithubWebhookSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		writeErr(w, r, 401, "unauthorized", "invalid webhook signature")
		return
	}
	event := r.Header.Get("X-GitHub-Event")
	deliveryID := r.Header.Get("X-GitHub-Delivery")
	if deliveryID != "" {
		seen, err := s.Store.RecordWebhookDelivery(r.Context(), deliveryID, event)
		if err == nil && seen {
			writeJSON(w, 200, map[string]bool{"duplicate": true})
			return
		}
	}
	if event != "push" {
		writeJSON(w, 200, map[string]bool{"ignored": true})
		return
	}
	var push githubapp.PushEvent
	if err := json.Unmarshal(body, &push); err != nil {
		writeErr(w, r, 400, "bad_request", "invalid push payload")
		return
	}
	if push.Deleted {
		writeJSON(w, 200, map[string]bool{"ignored": true})
		return
	}
	repo, err := s.Store.GetRepositoryByGithubID(r.Context(), push.Repository.ID)
	if err != nil || repo.ProjectID == "" || (push.Installation.ID != 0 && push.Installation.ID != repo.GithubInstallationID) {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "repository not connected to a project"})
		return
	}
	if push.Branch() != repo.ProductionBranch {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "not the production branch"})
		return
	}
	project, err := s.Store.GetProject(r.Context(), repo.ProjectID)
	if err != nil {
		writeJSON(w, 200, map[string]bool{"ignored": true})
		return
	}
	owner, err := s.Store.GetProfile(r.Context(), project.OwnerID)
	if err != nil || !owner.EmailVerified || project.Status == "deleted" || project.Status == "suspended" {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "owner/project not eligible"})
		return
	}
	now := time.Now().UTC()
	d := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "github", Status: "queued",
		CommitSHA: push.After, Branch: push.Branch(), Framework: project.Framework,
		QueuedAt: now, CreatedAt: now,
	}
	// Coalesce: a queued GitHub deployment for this project already covers
	// the latest push; don't stack queue entries.
	if deps, err := s.Store.ListDeploymentsByProject(r.Context(), project.ID); err == nil {
		for _, dep := range deps {
			if dep.Source == "github" && dep.Status == "queued" {
				writeJSON(w, 200, map[string]any{"ignored": true, "reason": "deployment already queued"})
				return
			}
		}
	}
	if err := s.Store.CreateDeployment(r.Context(), d); err != nil {
		if deliveryID != "" {
			s.Store.DeleteWebhookDelivery(r.Context(), deliveryID)
		}
		s.fail(w, r, err)
		return
	}
	if err := s.Store.EnqueueJob(r.Context(), &domain.Job{ID: domain.NewID(), DeploymentID: d.ID, State: "queued", CreatedAt: now}); err != nil {
		if deliveryID != "" {
			s.Store.DeleteWebhookDelivery(r.Context(), deliveryID)
		}
		s.fail(w, r, err)
		return
	}
	s.logs.Append(d.ID, fmt.Sprintf("Queued from GitHub push %s@%s", repo.FullName, push.Branch()))
	writeJSON(w, 202, map[string]string{"deploymentId": d.ID})
}

// --- Admin ---

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	users, _ := s.Store.ListProfiles(r.Context())
	projects, _ := s.Store.ListAllProjects(r.Context())
	deployments, _ := s.Store.ListAllDeployments(r.Context(), 20)
	queued, _ := s.Store.QueuedCount(r.Context())
	var storage int64
	for _, p := range projects {
		storage += p.StorageBytes
	}
	writeJSON(w, 200, map[string]any{
		"users": len(users), "projects": len(projects), "storageBytes": storage,
		"queuedJobs": queued, "recentDeployments": deployments,
	})
}
func (s *Server) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.ListProfiles(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, users)
}
func (s *Server) handleAdminProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.Store.ListAllProjects(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, p := range projects {
		s.decorate(p)
	}
	writeJSON(w, 200, projects)
}
func (s *Server) handleAdminDeployments(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListAllDeployments(r.Context(), 100)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, list)
}
func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListAudit(r.Context(), 100)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, list)
}
func (s *Server) handleAdminSuspend(suspend bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.Store.GetProject(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if suspend {
			p.Status = "suspended"
			s.publisherCall(r, "pause", p.Slug, "", nil)
		} else {
			p.Status = "paused"
		}
		s.Store.UpdateProject(r.Context(), p)
		action := "project.unsuspend"
		if suspend {
			action = "project.suspend"
		}
		s.audit(r.Context(), profileFrom(r).ID, action, "project", p.ID)
		writeJSON(w, 200, s.decorate(p))
	}
}
