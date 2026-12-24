package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func validAvatarURL(raw string) bool {
	if raw == "" {
		return true
	}
	if strings.HasPrefix(raw, "https://") && len(raw) <= 2048 {
		return true
	}
	for _, prefix := range []string{
		"data:image/png;base64,",
		"data:image/jpeg;base64,",
		"data:image/webp;base64,",
		"data:image/gif;base64,",
	} {
		if strings.HasPrefix(raw, prefix) && len(raw) <= 350*1024 {
			return true
		}
	}
	return false
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	p := profileFrom(r)
	var req struct {
		Name      *string `json:"name"`
		AvatarURL *string `json:"avatarUrl"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	name := p.Name
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" || len(trimmed) > 100 {
			writeErr(w, r, 422, "validation", "name must be 1-100 characters")
			return
		}
		name = trimmed
	}
	avatarURL := p.AvatarURL
	if req.AvatarURL != nil {
		trimmed := strings.TrimSpace(*req.AvatarURL)
		if !validAvatarURL(trimmed) {
			writeErr(w, r, 422, "validation", "avatar must be an https URL or an image (png/jpeg/webp/gif) under 250 KB")
			return
		}
		avatarURL = trimmed
	}
	updated, err := s.Store.UpdateProfile(r.Context(), p.ID, name, avatarURL)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, updated)
}

func (s *Server) handleDeleteMe(w http.ResponseWriter, r *http.Request) {
	p := profileFrom(r)
	now := time.Now().UTC()
	p.DeletedAt = &now
	// Soft delete: pause hosted projects, keep data for manual permanent deletion.
	projects, _ := s.Store.ListProjectsByOwner(r.Context(), p.ID)
	for _, proj := range projects {
		if proj.Status == "active" {
			err := s.publisherCall(r.Context(), "pause", proj.Slug, "", false)
			if err == nil {
				err = s.previewCall(r.Context(), proj, "pause")
			}
			if err != nil {
				writeErr(w, r, 502, "publisher_error", "publisher unreachable; account not deleted")
				return
			}
			proj.Status = "paused"
			s.Store.UpdateProject(r.Context(), proj)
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
	u.QueuedJobs, _ = s.Store.QueuedCount(r.Context())
	// Exact retained-release storage from the publisher (all retained
	// releases, not just latest output) when reachable.
	sites, sitesOK, bw, bwOK := s.publisherStats(r)
	var previews, previewBandwidth int64
	var total int64
	for _, p := range projects {
		deps, _ := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
		u.DeploymentsTotal += len(deps)
		counted := map[string]bool{}
		for _, d := range deps {
			if slug := d.SiteSlug(p); d.IsPreview() && !counted[slug] {
				counted[slug] = true
				previewBandwidth += bw[slug]
			}
		}
		if p.Status != "deleted" {
			previews += previewBytes(p, deps, sites, sitesOK)
			total += sites[p.Slug]
		}
	}
	// Conservative: never let publisher view undercut DB accounting.
	if sitesOK && total > u.StorageBytes {
		u.StorageBytes = total
	}
	u.StorageBytes += previews
	if bwOK {
		u.BandwidthMeasured = true
		u.BandwidthBytes = previewBandwidth
		for _, p := range projects {
			u.BandwidthBytes += bw[p.Slug]
		}
	}
	return u
}

// activeProjectCount is DB-only (no publisher HTTP) for lock-held quota checks.
func (s *Server) activeProjectCount(r *http.Request, ownerID string) int {
	projects, _ := s.Store.ListProjectsByOwner(r.Context(), ownerID)
	n := 0
	for _, p := range projects {
		if p.Status != "deleted" {
			n++
		}
	}
	return n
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
	includeDeleted := r.URL.Query().Get("include_deleted") == "true"
	out := make([]*domain.Project, 0, len(projects))
	for _, p := range projects {
		if !includeDeleted && p.Status == "deleted" {
			continue
		}
		s.decorate(p)
		out = append(out, p)
	}
	writeJSON(w, 200, out)
}

type projectRequest struct {
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	Framework      string `json:"framework"`
	RootDir        string `json:"rootDir"`
	PackageManager string `json:"packageManager"`
	NodeVersion    string `json:"nodeVersion"`
	SPAFallback    *bool  `json:"spaFallback"`

	PreviewDeployments *bool `json:"previewDeployments"`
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
	s.createMu.Lock()
	defer s.createMu.Unlock()
	if s.activeProjectCount(r, me.ID) >= domain.MaxProjectsPerAccount {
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
		PreviewDeployments: req.PreviewDeployments != nil && *req.PreviewDeployments,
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
	if req.PreviewDeployments != nil {
		p.PreviewDeployments = *req.PreviewDeployments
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
	if p.Status == "suspended" {
		writeErr(w, r, 422, "validation", "a suspended project cannot be deleted")
		return
	}
	permanent := r.URL.Query().Get("permanent") == "true"
	if permanent {
		// Allow 1-click permanent deletion for soft-deleted or never-published projects.
		if p.Status != "deleted" && p.CurrentDeploymentID != "" {
			writeErr(w, r, 422, "validation", "soft-delete the project first, then permanently delete")
			return
		}
		if !s.cancelActiveDeployments(w, r, p) {
			return
		}
		if err := s.previewCall(r.Context(), p, "delete"); err != nil {
			writeErr(w, r, 502, "publisher_error", "publisher could not delete preview sites; nothing was deleted")
			return
		}
		s.Store.UnlinkProjectRepositories(r.Context(), p.ID)
		s.Store.DeleteProjectRow(r.Context(), p.ID)
		s.audit(r.Context(), profileFrom(r).ID, "project.delete_permanent", "project", p.ID)
		writeJSON(w, 200, map[string]bool{"deleted": true, "permanent": true})
		return
	}
	if !s.cancelActiveDeployments(w, r, p) {
		return
	}
	if err := s.previewCall(r.Context(), p, "delete"); err != nil {
		writeErr(w, r, 502, "publisher_error", "publisher could not delete preview sites; project unchanged")
		return
	}
	if p.CurrentDeploymentID != "" {
		if err := s.publisherCall(r.Context(), "delete", p.Slug, "", true); err != nil {
			writeErr(w, r, 502, "publisher_error", "publisher could not delete the site; project unchanged")
			return
		}
	}
	if err := s.clearReleases(r.Context(), p, func(*domain.Deployment) bool { return true }); err != nil {
		s.fail(w, r, err)
		return
	}
	now := time.Now().UTC()
	p.CurrentDeploymentID = ""
	p.StorageBytes = 0
	p.Status = "deleted"
	p.DeletedAt = &now
	s.Store.UnlinkProjectRepositories(r.Context(), p.ID)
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
	s.createMu.Lock()
	defer s.createMu.Unlock()
	if s.activeProjectCount(r, profileFrom(r).ID) >= domain.MaxProjectsPerAccount {
		writeErr(w, r, 422, "quota_exceeded", "project limit reached; delete another project before restoring")
		return
	}
	p.Status = "paused" // restore paused; owner resumes explicitly
	p.DeletedAt = nil
	if err := s.Store.UpdateProject(r.Context(), p); err != nil {
		if err == domain.ErrConflict {
			writeErr(w, r, 409, "slug_taken", "that slug is now in use by another project")
			return
		}
		s.fail(w, r, err)
		return
	}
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
		var err error
		if pause {
			if err = s.publisherCall(r.Context(), action, p.Slug, "", false); err == nil {
				err = s.previewCall(r.Context(), p, action)
			}
		} else {
			if err = s.previewCall(r.Context(), p, action); err == nil {
				err = s.publisherCall(r.Context(), action, p.Slug, "", false)
			}
			if err != nil {
				s.previewCall(r.Context(), p, "pause")
			}
		}
		if err != nil {
			writeErr(w, r, 502, "publisher_error", "publisher unreachable; project state unchanged")
			return
		}
		p.Status = newStatus
		s.Store.UpdateProject(r.Context(), p)
		writeJSON(w, 200, s.decorate(p))
	}
}

// publisherCall sends a signed control request to the publisher service.
func (s *Server) publisherCall(ctx context.Context, action, slug, deploymentID string, permanent bool) error {
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{
		Action: action, Slug: slug, DeploymentID: deploymentID,
	}, 5*time.Minute)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"slug": slug, "deploymentId": deploymentID, "permanent": permanent})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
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
	s.decorateDeployments(p, list, list)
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
	if reason := publishBlocked(p, d); reason != "" {
		writeErr(w, r, 422, "validation", "previews need an active project; "+reason)
		return false
	}
	// Queue abuse caps: global concurrency is 1, so bound queued work.
	queuedProject, queuedAccount := s.activeDeploymentCounts(r.Context(), p.OwnerID, p.ID)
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
	if d.ID == "" {
		d.ID = domain.NewID()
	}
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
		s.failDeployment(r.Context(), d, p, "could not queue the deployment")
		s.fail(w, r, err)
		return false
	}
	s.logs.Append(d.ID, "Deployment queued ("+d.Source+") for "+d.SiteSlug(p))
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
			Environment  string `json:"environment"`
			Branch       string `json:"branch"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		repo, err := s.Store.GetRepository(r.Context(), req.RepositoryID)
		if err != nil || repo.OwnerID != profileFrom(r).ID {
			writeErr(w, r, 404, "not_found", "repository not found")
			return
		}
		environment, ok := parseEnvironment(w, r, req.Environment)
		if !ok {
			return
		}
		branch := repo.ProductionBranch
		if environment == domain.EnvironmentPreview {
			branch = req.Branch
			if !validBranch(branch) {
				writeErr(w, r, 422, "validation", "a valid branch is required for a preview deployment")
				return
			}
		} else if req.Branch != "" && req.Branch != repo.ProductionBranch {
			writeErr(w, r, 422, "validation", "production deployments use the production branch")
			return
		}
		repo.ProjectID = p.ID
		s.Store.UpsertRepository(r.Context(), repo)
		p.GithubRepoID, p.GithubRepoFullName, p.ProductionBranch = repo.ID, repo.FullName, repo.ProductionBranch
		d := &domain.Deployment{Source: "github", Branch: branch, Environment: environment}
		if s.enqueueDeployment(w, r, p, d) {
			s.writeDeployment(w, r, 202, p, d)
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
	environment, ok := parseEnvironment(w, r, r.FormValue("environment"))
	if !ok {
		return
	}
	// Pre-assign the deployment ID and stage directly at the final path,
	// so the worker/builder can never race a rename.
	deploymentID := domain.NewID()
	tmpPath := filepath.Join(s.Cfg.DataDir, "uploads", deploymentID+".zip")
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
	d := &domain.Deployment{ID: deploymentID, Source: "zip", SourcePath: tmpPath, Environment: environment}
	if !s.enqueueDeployment(w, r, p, d) {
		os.Remove(tmpPath)
		return
	}
	s.writeDeployment(w, r, 202, p, d)
}

func parseEnvironment(w http.ResponseWriter, r *http.Request, environment string) (string, bool) {
	switch environment {
	case "", domain.EnvironmentProduction:
		return domain.EnvironmentProduction, true
	case domain.EnvironmentPreview:
		return environment, true
	}
	writeErr(w, r, 422, "validation", "environment must be production or preview")
	return "", false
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

func (s *Server) ownedDeploymentWrite(w http.ResponseWriter, r *http.Request, id string) (*domain.Deployment, *domain.Project) {
	d, p := s.ownedDeployment(w, r, id)
	if d == nil {
		return nil, nil
	}
	if p.OwnerID != profileFrom(r).ID {
		writeErr(w, r, 404, "not_found", "deployment not found")
		return nil, nil
	}
	return d, p
}

func (s *Server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	if d, p := s.ownedDeployment(w, r, chi.URLParam(r, "id")); d != nil {
		s.writeDeployment(w, r, 200, p, d)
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
	var lines []string
	var ch chan string
	if d.Terminal() {
		lines = s.logs.Lines(d.ID)
	} else {
		lines, ch = s.logs.Subscribe(d.ID)
		if ch == nil {
			writeErr(w, r, 429, "rate_limited", "too many log streams; retry shortly")
			return
		}
		defer s.logs.Unsubscribe(d.ID, ch)
	}
	send := func(line string) {
		raw, _ := json.Marshal(map[string]string{"line": line})
		fmt.Fprintf(w, "data: %s\n\n", raw)
	}
	for _, line := range lines {
		send(line)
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
			send(line)
			flusher.Flush()
		case <-ticker.C:
			current, err := s.Store.GetDeployment(r.Context(), d.ID)
			if err == nil && current.Terminal() {
				for len(ch) > 0 {
					send(<-ch)
				}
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
	d, p := s.ownedDeploymentWrite(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	deps, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, dep := range deps {
		if !dep.Terminal() {
			writeErr(w, r, 409, "conflict", "a deployment is already in progress for this project")
			return
		}
	}
	var next *domain.Deployment
	if d.Source == "github" {
		next = &domain.Deployment{Source: "github", Branch: d.Branch, CommitSHA: d.CommitSHA, Environment: d.Environment, CommitMessage: d.CommitMessage, CommitAuthor: d.CommitAuthor}
	} else if d.IsPreview() {
		writeErr(w, r, 422, "validation", "a ZIP preview cannot be redeployed; upload the ZIP again")
		return
	} else if d.Status == "success" {
		// ZIP source is deleted after deploy; redeploy re-activates the release.
		if !retainedReleases(deps)[releaseOf(d)] {
			writeErr(w, r, 422, "validation", "that release is no longer retained; upload the ZIP again")
			return
		}
		next = &domain.Deployment{Source: "redeploy", TargetDeploymentID: releaseOf(d)}
	} else {
		writeErr(w, r, 422, "validation", "only a successful deployment or a GitHub deployment can be redeployed; upload the ZIP again")
		return
	}
	if s.enqueueDeployment(w, r, p, next) {
		s.writeDeployment(w, r, 202, p, next)
	}
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	d, p := s.ownedDeploymentWrite(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	if d.Status != "success" || d.IsPreview() {
		writeErr(w, r, 422, "validation", "can only roll back to a successful production deployment")
		return
	}
	deps, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !retainedReleases(deps)[releaseOf(d)] {
		writeErr(w, r, 422, "validation", "that release is no longer retained")
		return
	}
	next := &domain.Deployment{Source: "rollback", TargetDeploymentID: releaseOf(d)}
	if s.enqueueDeployment(w, r, p, next) {
		s.writeDeployment(w, r, 202, p, next)
	}
}

func (s *Server) handleCancelDeployment(w http.ResponseWriter, r *http.Request) {
	d, p := s.ownedDeploymentWrite(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	if d.Terminal() || !s.cancelDeployment(r.Context(), d, p) {
		writeErr(w, r, 422, "validation", "only queued or building deployments can be cancelled")
		return
	}
	s.writeDeployment(w, r, 200, p, d)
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
	if !s.Cfg.IsLocal() && !s.Github.Configured() {
		writeErr(w, r, 503, "github_not_configured", "GitHub App is not configured on this instance")
		return
	}
	if !s.Cfg.IsLocal() {
		// Ownership proof: the installation's account must match the
		// caller's verified GitHub identity (Supabase server-side lookup).
		// Signed state alone does not bind an installation ID. Org
		// installations are rejected until an OAuth-based flow exists.
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		identity := s.supabaseIdentity(token)
		if identity.githubLogin == "" || !strings.EqualFold(identity.githubLogin, req.AccountLogin) {
			writeErr(w, r, 403, "forbidden", "installation account does not match your linked GitHub identity; sign in/link GitHub first")
			return
		}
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

func (s *Server) syncUserGithubRepos(ctx context.Context, ownerID string) {
	if !s.Github.Configured() {
		return
	}
	installations, err := s.Store.ListInstallations(ctx, ownerID)
	if err != nil {
		return
	}
	existing, _ := s.Store.ListRepositories(ctx, ownerID)
	for _, inst := range installations {
		live, err := s.Github.ListInstallationRepos(ctx, inst.InstallationID)
		if err != nil {
			if errors.Is(err, githubapp.ErrInstallationNotFound) {
				s.Store.DeleteInstallation(ctx, inst.ID)
			} else {
				s.log().Warn("github live repo sync failed", "installation", inst.InstallationID, "err", err)
			}
			continue
		}
		liveIDs := make(map[int64]bool, len(live))
		for _, repo := range live {
			liveIDs[repo.ID] = true
			s.Store.UpsertRepository(ctx, &domain.GithubRepository{
				ID: domain.NewID(), InstallationID: inst.ID, GithubInstallationID: inst.InstallationID,
				OwnerID: ownerID, GithubRepoID: repo.ID, FullName: repo.FullName,
				DefaultBranch: repo.DefaultBranch, ProductionBranch: repo.DefaultBranch,
				CreatedAt: time.Now().UTC(),
			})
		}
		for _, old := range existing {
			if old.InstallationID == inst.ID && !liveIDs[old.GithubRepoID] {
				s.Store.DeleteRepository(ctx, old.ID)
			}
		}
	}
}

func (s *Server) handleListRepositories(w http.ResponseWriter, r *http.Request) {
	ownerID := profileFrom(r).ID
	s.syncUserGithubRepos(r.Context(), ownerID)
	repos, err := s.Store.ListRepositories(r.Context(), ownerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, repos)
}

func (s *Server) handleDetectRepository(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetRepository(r.Context(), chi.URLParam(r, "id"))
	if err != nil || repo.OwnerID != profileFrom(r).ID {
		writeErr(w, r, 404, "not_found", "repository not found")
		return
	}
	if !s.Github.Configured() {
		writeJSON(w, 200, &githubapp.DetectedConfig{Framework: "plain", PackageManager: "npm", SPAFallback: false, Detected: false})
		return
	}
	branch := strings.TrimSpace(r.URL.Query().Get("branch"))
	if branch == "" {
		branch = repo.ProductionBranch
		if branch == "" {
			branch = repo.DefaultBranch
		}
	}
	rootDir := strings.TrimSpace(r.URL.Query().Get("rootDir"))
	if rootDir == "" {
		rootDir = "."
	}
	cfg, err := s.Github.DetectProject(r.Context(), repo.GithubInstallationID, repo.GithubRepoID, repo.FullName, branch, rootDir)
	if err != nil {
		writeJSON(w, 200, &githubapp.DetectedConfig{Framework: "plain", PackageManager: "npm", SPAFallback: false, Detected: false})
		return
	}
	writeJSON(w, 200, cfg)
}

func (s *Server) handleListRepositoryBranches(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetRepository(r.Context(), chi.URLParam(r, "id"))
	if err != nil || repo.OwnerID != profileFrom(r).ID {
		writeErr(w, r, 404, "not_found", "repository not found")
		return
	}
	def := repo.ProductionBranch
	if def == "" {
		def = repo.DefaultBranch
	}
	if def == "" {
		def = "main"
	}
	var branches []string
	if s.Github.Configured() {
		if list, err := s.Github.ListBranches(r.Context(), repo.GithubInstallationID, repo.GithubRepoID, repo.FullName); err == nil && len(list) > 0 {
			branches = list
		}
	}
	if len(branches) == 0 {
		branches = []string{def}
	}
	writeJSON(w, 200, map[string]any{"branches": branches})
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
			if proj := s.ownedProjectWrite(w, r, req.ProjectID); proj == nil {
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
	if req.ProjectID != "" && s.ownedProjectWrite(w, r, req.ProjectID) == nil {
		return
	}
	if s.Github.Configured() {
		// Caller-supplied repo identity is only accepted if GitHub confirms
		// the repo is in this installation's authorized list.
		repos, err := s.Github.ListInstallationRepos(r.Context(), inst.InstallationID)
		if err != nil {
			writeErr(w, r, 502, "github_error", "could not verify repository with GitHub")
			return
		}
		found := false
		for _, gr := range repos {
			if gr.ID == req.GithubRepoID {
				req.FullName = gr.FullName
				req.DefaultBranch = gr.DefaultBranch
				found = true
			}
		}
		if !found {
			writeErr(w, r, 422, "validation", "repository is not authorized for this installation")
			return
		}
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
	if event == "installation" {
		var payload struct {
			Action       string `json:"action"`
			Installation struct {
				ID int64 `json:"id"`
			} `json:"installation"`
		}
		if err := json.Unmarshal(body, &payload); err == nil && payload.Action == "deleted" && payload.Installation.ID != 0 {
			if inst, err := s.Store.GetInstallationByGithubID(r.Context(), payload.Installation.ID); err == nil {
				s.Store.DeleteInstallation(r.Context(), inst.ID)
			}
		}
		writeJSON(w, 200, map[string]bool{"handled": true})
		return
	}
	if event == "installation_repositories" {
		var payload struct {
			Action              string `json:"action"`
			RepositoriesRemoved []struct {
				ID int64 `json:"id"`
			} `json:"repositories_removed"`
		}
		if err := json.Unmarshal(body, &payload); err == nil && payload.Action == "removed" {
			for _, rem := range payload.RepositoriesRemoved {
				if repo, err := s.Store.GetRepositoryByGithubID(r.Context(), rem.ID); err == nil {
					s.Store.DeleteRepository(r.Context(), repo.ID)
				}
			}
		}
		writeJSON(w, 200, map[string]bool{"handled": true})
		return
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
	if !strings.HasPrefix(push.Ref, "refs/heads/") {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "not a branch"})
		return
	}
	repo, err := s.Store.GetRepositoryByGithubID(r.Context(), push.Repository.ID)
	if err != nil || repo.ProjectID == "" || (push.Installation.ID != 0 && push.Installation.ID != repo.GithubInstallationID) {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "repository not connected to a project"})
		return
	}
	branch := push.Branch()
	preview := branch != repo.ProductionBranch
	project, err := s.Store.GetProject(r.Context(), repo.ProjectID)
	if err != nil {
		writeJSON(w, 200, map[string]bool{"ignored": true})
		return
	}
	retry := func(err error) {
		if deliveryID != "" {
			s.Store.DeleteWebhookDelivery(r.Context(), deliveryID)
		}
		s.fail(w, r, err)
	}
	if push.Deleted {
		removed := false
		if preview {
			if removed, err = s.removeBranchPreview(r.Context(), project, branch); err != nil {
				retry(err)
				return
			}
		}
		writeJSON(w, 200, map[string]bool{"ignored": !removed, "removed": removed})
		return
	}
	if preview && !project.PreviewDeployments {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "not the production branch"})
		return
	}
	owner, err := s.Store.GetProfile(r.Context(), project.OwnerID)
	if err != nil || !owner.EmailVerified {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "owner/project not eligible"})
		return
	}
	now := time.Now().UTC()
	d := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "github", Status: "queued",
		CommitSHA: push.After, Branch: branch, Framework: project.Framework,
		Environment: domain.EnvironmentProduction,
		QueuedAt:    now, CreatedAt: now,
	}
	if preview {
		d.Environment = domain.EnvironmentPreview
	}
	if head := push.HeadCommit; head != nil {
		message, _, _ := strings.Cut(head.Message, "\n")
		d.CommitMessage = truncateRunes(strings.TrimSpace(message), 200)
		d.CommitAuthor = truncateRunes(head.Author.Name, 100)
	}
	if publishBlocked(project, d) != "" {
		writeJSON(w, 200, map[string]any{"ignored": true, "reason": "owner/project not eligible"})
		return
	}
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	queuedID, err := s.coalesceQueuedPush(r.Context(), d)
	if err != nil {
		retry(err)
		return
	}
	if queuedID != "" {
		s.logs.Append(queuedID, "Updated to the newer push of "+branch)
		writeJSON(w, 202, map[string]any{"deploymentId": queuedID, "coalesced": true})
		return
	}
	if preview {
		if inProject, inAccount := s.activeDeploymentCounts(r.Context(), project.OwnerID, project.ID); inProject >= 2 || inAccount >= 5 {
			writeJSON(w, 200, map[string]any{"ignored": true, "reason": "too many queued deployments"})
			return
		}
	}
	if err := s.Store.CreateDeployment(r.Context(), d); err != nil {
		retry(err)
		return
	}
	if err := s.Store.EnqueueJob(r.Context(), &domain.Job{ID: domain.NewID(), DeploymentID: d.ID, State: "queued", CreatedAt: now}); err != nil {
		s.failDeployment(r.Context(), d, project, "could not queue the deployment")
		retry(err)
		return
	}
	s.logs.Append(d.ID, fmt.Sprintf("Queued from GitHub push %s@%s", repo.FullName, branch))
	writeJSON(w, 202, map[string]string{"deploymentId": d.ID})
}

// --- Admin ---

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	users, _ := s.Store.ListProfiles(r.Context())
	projects, _ := s.Store.ListAllProjects(r.Context())
	deployments, _ := s.Store.ListAllDeployments(r.Context(), 20)
	queued, _ := s.Store.QueuedCount(r.Context())
	var storage int64
	activeProjects := 0
	for _, p := range projects {
		if p.Status == "deleted" {
			continue
		}
		activeProjects++
		storage += p.StorageBytes
	}
	writeJSON(w, 200, map[string]any{
		"users": len(users), "projects": activeProjects, "storageBytes": storage,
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
	includeDeleted := r.URL.Query().Get("include_deleted") == "true"
	out := make([]*domain.Project, 0, len(projects))
	for _, p := range projects {
		if !includeDeleted && p.Status == "deleted" {
			continue
		}
		s.decorate(p)
		out = append(out, p)
	}
	writeJSON(w, 200, out)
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
			err := s.publisherCall(r.Context(), "pause", p.Slug, "", false)
			if err == nil {
				err = s.previewCall(r.Context(), p, "pause")
			}
			if err != nil {
				writeErr(w, r, 502, "publisher_error", "publisher unreachable; project not suspended")
				return
			}
			p.Status = "suspended"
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

// handleAdminQuota sets/clears a per-project storage quota override.
func (s *Server) handleAdminQuota(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.GetProject(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var req struct {
		QuotaStorageBytes *int64 `json:"quotaStorageBytes"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.QuotaStorageBytes != nil && (*req.QuotaStorageBytes <= 0 || *req.QuotaStorageBytes > domain.MaxOutputBytes) {
		writeErr(w, r, 422, "validation", "quota must be between 1 byte and 100 MB (publisher hard cap), or null")
		return
	}
	p.QuotaStorageOverride = req.QuotaStorageBytes
	if err := s.Store.UpdateProject(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r.Context(), profileFrom(r).ID, "admin.quota", "project", p.ID)
	writeJSON(w, 200, s.decorate(p))
}

// handleAdminCancelDeployment cancels a stuck queued/building deployment.
func (s *Server) handleAdminCancelDeployment(w http.ResponseWriter, r *http.Request) {
	d, err := s.Store.GetDeployment(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if d.Terminal() {
		writeErr(w, r, 422, "validation", "deployment already finished")
		return
	}
	if d.Status == "publishing" {
		writeErr(w, r, 409, "conflict", "deployment is publishing and cannot be cancelled safely")
		return
	}
	p, _ := s.Store.GetProject(r.Context(), d.ProjectID)
	if !s.cancelDeployment(r.Context(), d, p) {
		writeErr(w, r, 409, "conflict", "deployment could not be cancelled from state "+d.Status)
		return
	}
	s.audit(r.Context(), profileFrom(r).ID, "admin.cancel_deployment", "deployment", d.ID)
	writeJSON(w, 200, d)
}

// publisherBandwidth fetches measured per-slug bytes from the publisher.
// Best effort: usage still renders when the publisher is unreachable.
func (s *Server) publisherBandwidth(r *http.Request) (map[string]int64, bool) {
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{Action: "admin"}, 5*time.Minute)
	if err != nil {
		return nil, false
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		strings.TrimRight(s.Cfg.PublisherURL, "/")+"/bandwidth", nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("X-Publish-Token", token)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, false
	}
	var out struct {
		BandwidthBytesBySlug map[string]int64 `json:"bandwidthBytesBySlug"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil, false
	}
	return out.BandwidthBytesBySlug, true
}

// handleClaimInstallationsOAuth claims installations the caller provably
// controls: personal installations matching their GitHub login, and org
// installations where GitHub reports them as an active org admin.
// Read-only org members can never claim. Repos sync from the
// user-accessible list only.
func (s *Server) handleClaimInstallationsOAuth(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.GithubAppClientID == "" || s.Cfg.GithubAppClientSecret == "" {
		writeErr(w, r, 503, "github_not_configured", "GitHub App OAuth is not configured")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &req) || req.Code == "" {
		writeErr(w, r, 422, "validation", "code is required")
		return
	}
	userToken, err := s.Github.ExchangeOAuthCode(r.Context(), req.Code)
	if err != nil {
		writeErr(w, r, 502, "github_error", "GitHub OAuth exchange failed")
		return
	}
	login, err := s.Github.UserLogin(r.Context(), userToken)
	if err != nil {
		writeErr(w, r, 502, "github_error", "could not verify GitHub user")
		return
	}
	installations, err := s.Github.ListUserInstallations(r.Context(), userToken)
	if err != nil {
		writeErr(w, r, 502, "github_error", "could not list your GitHub installations")
		return
	}
	// Decide eligibility for every installation before claiming any, so a
	// mixed list never partially claims then errors.
	type eligible struct {
		inst  githubapp.UserInstallation
		repos []githubapp.Repo
	}
	var todo []eligible
	skipped := []map[string]any{}
	for _, in := range installations {
		allowed := false
		if in.AccountType == "Organization" {
			allowed, _ = s.Github.IsOrgAdmin(r.Context(), userToken, in.AccountLogin)
		} else {
			allowed = strings.EqualFold(login, in.AccountLogin)
		}
		if !allowed {
			skipped = append(skipped, map[string]any{
				"installationId": in.ID, "accountLogin": in.AccountLogin,
				"reason": "requires account owner or organization admin",
			})
			continue
		}
		repos, _ := s.Github.ListUserInstallationRepos(r.Context(), userToken, in.ID)
		todo = append(todo, eligible{in, repos})
	}
	claimed := []map[string]any{}
	for _, e := range todo {
		inst := &domain.GithubInstallation{
			ID: domain.NewID(), OwnerID: profileFrom(r).ID,
			InstallationID: e.inst.ID, AccountLogin: e.inst.AccountLogin,
			CreatedAt: time.Now().UTC(),
		}
		if err := s.Store.UpsertInstallation(r.Context(), inst); err != nil {
			skipped = append(skipped, map[string]any{
				"installationId": e.inst.ID, "accountLogin": e.inst.AccountLogin,
				"reason": "already claimed by another account",
			})
			continue
		}
		for _, repo := range e.repos {
			s.Store.UpsertRepository(r.Context(), &domain.GithubRepository{
				ID: domain.NewID(), InstallationID: inst.ID, GithubInstallationID: e.inst.ID,
				OwnerID: profileFrom(r).ID, GithubRepoID: repo.ID, FullName: repo.FullName,
				DefaultBranch: repo.DefaultBranch, ProductionBranch: repo.DefaultBranch,
			})
		}
		claimed = append(claimed, map[string]any{
			"installationId": e.inst.ID, "accountLogin": e.inst.AccountLogin, "accountType": e.inst.AccountType,
		})
	}
	s.audit(r.Context(), profileFrom(r).ID, "github.installation.claim_oauth", "github_installation", "")
	writeJSON(w, 200, map[string]any{"claimed": claimed, "skipped": skipped})
}

type publisherStatsCache struct {
	mu        sync.Mutex
	at        time.Time
	sites     map[string]int64
	sitesOK   bool
	bandwidth map[string]int64
	bwOK      bool
}

var pubStats publisherStatsCache

// publisherStats fetches sites+bandwidth in parallel, cached 5s, so usage
// and quota checks never stall on a slow publisher.
func (s *Server) publisherStats(r *http.Request) (map[string]int64, bool, map[string]int64, bool) {
	pubStats.mu.Lock()
	if time.Since(pubStats.at) < 5*time.Second {
		defer pubStats.mu.Unlock()
		return pubStats.sites, pubStats.sitesOK, pubStats.bandwidth, pubStats.bwOK
	}
	pubStats.mu.Unlock()
	var sites, bw map[string]int64
	var sitesOK, bwOK bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); sites, sitesOK = s.publisherSites(r.Context(), 2*time.Second) }()
	go func() { defer wg.Done(); bw, bwOK = s.publisherBandwidth(r) }()
	wg.Wait()
	pubStats.mu.Lock()
	pubStats.at, pubStats.sites, pubStats.sitesOK = time.Now(), sites, sitesOK
	pubStats.bandwidth, pubStats.bwOK = bw, bwOK
	pubStats.mu.Unlock()
	return sites, sitesOK, bw, bwOK
}

type publishedSite struct {
	Slug         string `json:"slug"`
	StorageBytes int64  `json:"storageBytes"`
	Paused       bool   `json:"paused"`
}

func (s *Server) publisherSites(ctx context.Context, timeout time.Duration) (map[string]int64, bool) {
	sites, ok := s.publisherSiteList(ctx, timeout)
	if !ok {
		return nil, false
	}
	m := map[string]int64{}
	for _, site := range sites {
		m[site.Slug] = site.StorageBytes
	}
	return m, true
}

func (s *Server) publisherSiteList(ctx context.Context, timeout time.Duration) ([]publishedSite, bool) {
	token, err := pubtoken.Mint(s.Cfg.PublisherHMACKey, pubtoken.Claims{Action: "admin"}, 5*time.Minute)
	if err != nil {
		return nil, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(s.Cfg.PublisherURL, "/")+"/sites", nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("X-Publish-Token", token)
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, false
	}
	var out struct {
		Sites []publishedSite `json:"sites"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil, false
	}
	return out.Sites, true
}
