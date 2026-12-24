package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/prashantshirk/sitehost/internal/domain"
)

const (
	maxLivePreviews  = 5
	siteListDeadline = 15 * time.Second
)

var gitBranchRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/@+-]{0,254}$`)

func validBranch(branch string) bool {
	return gitBranchRe.MatchString(branch) && !strings.Contains(branch, "..")
}

func truncateRunes(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

func publishBlocked(p *domain.Project, d *domain.Deployment) string {
	if p.Status == "deleted" || p.Status == "suspended" || (d.IsPreview() && p.Status != "active") {
		return "project is " + p.Status
	}
	return ""
}

func releaseOf(d *domain.Deployment) string {
	if d.ReleaseID != "" {
		return d.ReleaseID
	}
	return d.ID
}

func finishedAt(d *domain.Deployment) time.Time {
	if d.FinishedAt != nil {
		return *d.FinishedAt
	}
	return d.CreatedAt
}

func retainedReleases(all []*domain.Deployment) map[string]bool {
	var published []*domain.Deployment
	for _, d := range all {
		if !d.IsPreview() && d.Status == "success" && d.ReleaseID != "" && (d.Source == "zip" || d.Source == "github") {
			published = append(published, d)
		}
	}
	sort.Slice(published, func(i, j int) bool { return finishedAt(published[i]).After(finishedAt(published[j])) })
	out := map[string]bool{}
	for i := 0; i < len(published) && i < domain.ReleasesRetained; i++ {
		out[releaseOf(published[i])] = true
	}
	return out
}

func (s *Server) decorateDeployments(p *domain.Project, all, out []*domain.Deployment) {
	retained := retainedReleases(all)
	newest := map[string]*domain.Deployment{}
	for _, d := range all {
		if d.IsPreview() && d.Status == "success" {
			slug := d.SiteSlug(p)
			if held := newest[slug]; held == nil || finishedAt(d).After(finishedAt(held)) {
				newest[slug] = d
			}
		}
	}
	for _, d := range out {
		d.ProjectName = p.Name
		d.Rollbackable = !d.IsPreview() && d.Status == "success" && retained[releaseOf(d)]
		d.URL = ""
		if d.Status != "success" {
			continue
		}
		slug := d.SiteSlug(p)
		live := releaseOf(d) == p.CurrentDeploymentID
		if d.IsPreview() {
			live = d.ReleaseID != "" && newest[slug] != nil && newest[slug].ID == d.ID
		}
		if live {
			d.URL = s.Cfg.ProjectURL(slug)
		}
	}
}

func (s *Server) writeDeployment(w http.ResponseWriter, r *http.Request, status int, p *domain.Project, d *domain.Deployment) {
	all, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.decorateDeployments(p, all, []*domain.Deployment{d})
	writeJSON(w, status, d)
}

func (s *Server) handleListMyDeployments(w http.ResponseWriter, r *http.Request) {
	me := profileFrom(r)
	list, err := s.Store.ListDeploymentsByOwner(r.Context(), me.ID, 100)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	projects, err := s.Store.ListProjectsByOwner(r.Context(), me.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	byProject := map[string][]*domain.Deployment{}
	for _, d := range list {
		byProject[d.ProjectID] = append(byProject[d.ProjectID], d)
	}
	for _, p := range projects {
		if len(byProject[p.ID]) == 0 {
			continue
		}
		all, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.decorateDeployments(p, all, byProject[p.ID])
	}
	writeJSON(w, 200, list)
}

func (s *Server) handlePromote(w http.ResponseWriter, r *http.Request) {
	d, p := s.ownedDeploymentWrite(w, r, chi.URLParam(r, "id"))
	if d == nil {
		return
	}
	if !d.IsPreview() || d.Source != "github" || d.Status != "success" {
		writeErr(w, r, 422, "validation", "only a successful GitHub preview deployment can be promoted to production")
		return
	}
	next := &domain.Deployment{Source: "github", Branch: d.Branch, CommitSHA: d.CommitSHA, CommitMessage: d.CommitMessage, CommitAuthor: d.CommitAuthor}
	if s.enqueueDeployment(w, r, p, next) {
		s.writeDeployment(w, r, 202, p, next)
	}
}

func (s *Server) activeDeploymentCounts(ctx context.Context, ownerID, projectID string) (inProject, inAccount int) {
	projects, err := s.Store.ListProjectsByOwner(ctx, ownerID)
	if err != nil {
		return 0, 0
	}
	for _, p := range projects {
		deps, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
		if err != nil {
			continue
		}
		for _, d := range deps {
			if !d.Terminal() {
				inAccount++
				if p.ID == projectID {
					inProject++
				}
			}
		}
	}
	return inProject, inAccount
}

func (s *Server) coalesceQueuedPush(ctx context.Context, push *domain.Deployment) (string, error) {
	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	deps, err := s.Store.ListDeploymentsByProject(ctx, push.ProjectID)
	if err != nil {
		return "", err
	}
	for _, d := range deps {
		if d.Source == "github" && d.Status == "queued" && d.Branch == push.Branch && d.IsPreview() == push.IsPreview() {
			d.CommitSHA, d.CommitMessage, d.CommitAuthor = push.CommitSHA, push.CommitMessage, push.CommitAuthor
			return d.ID, s.Store.UpdateDeployment(ctx, d)
		}
	}
	return "", nil
}

func (s *Server) cancelDeployment(ctx context.Context, d *domain.Deployment, p *domain.Project) bool {
	s.setStatus(ctx, d, "cancelled", "Deployment cancelled")
	if d.Status != "cancelled" {
		return false
	}
	s.Store.CancelQueuedJob(ctx, d.ID)
	if cancel, ok := s.cancels.Load(d.ID); ok {
		cancel.(context.CancelFunc)()
	}
	s.cleanupDeployment(ctx, d, p)
	return true
}

func (s *Server) cancelActiveDeployments(w http.ResponseWriter, r *http.Request, p *domain.Project) bool {
	deps, err := s.Store.ListDeploymentsByProject(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	for _, d := range deps {
		if d.Terminal() || s.cancelDeployment(r.Context(), d, p) || d.Terminal() {
			continue
		}
		writeErr(w, r, 409, "conflict", "a deployment is publishing; retry shortly")
		return false
	}
	return true
}

func (s *Server) deleteSite(ctx context.Context, p *domain.Project, slug string) error {
	if err := s.clearReleases(ctx, p, func(d *domain.Deployment) bool { return d.IsPreview() && d.SiteSlug(p) == slug }); err != nil {
		return err
	}
	return s.publisherCall(ctx, "delete", slug, "", true)
}

func (s *Server) clearReleases(ctx context.Context, p *domain.Project, match func(*domain.Deployment) bool) error {
	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	deps, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
	if err != nil {
		return err
	}
	for _, d := range deps {
		if d.ReleaseID != "" && match(d) {
			d.ReleaseID = ""
			if err := s.Store.UpdateDeployment(ctx, d); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Server) removeBranchPreview(ctx context.Context, p *domain.Project, branch string) (bool, error) {
	deps, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
	if err != nil {
		return false, err
	}
	slug := ""
	for _, d := range deps {
		if d.IsPreview() && d.Branch == branch {
			slug = d.SiteSlug(p)
			if !d.Terminal() && !s.cancelDeployment(ctx, d, p) {
				s.failDeployment(ctx, d, p, "branch was deleted")
			}
		}
	}
	if slug == "" {
		return false, nil
	}
	return true, s.deleteSite(ctx, p, slug)
}

var errPublisherSites = errors.New("publisher site list unavailable")

func (s *Server) previewSlugs(ctx context.Context, p *domain.Project) ([]string, error) {
	deps, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	pending := map[string]bool{}
	for _, d := range deps {
		if d.IsPreview() {
			slug := d.SiteSlug(p)
			pending[slug] = pending[slug] || !d.Terminal()
		}
	}
	if len(pending) == 0 {
		return nil, nil
	}
	sites, ok := s.publisherSites(ctx, siteListDeadline)
	if !ok {
		return nil, errPublisherSites
	}
	var out []string
	for slug, inFlight := range pending {
		if _, exists := sites[slug]; exists || inFlight {
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s *Server) previewCall(ctx context.Context, p *domain.Project, action string) error {
	slugs, err := s.previewSlugs(ctx, p)
	if err != nil {
		return err
	}
	for _, slug := range slugs {
		if action == "delete" {
			err = s.deleteSite(ctx, p, slug)
		} else {
			err = s.publisherCall(ctx, action, slug, "", false)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) prunePreviews(ctx context.Context, p *domain.Project, keep string) {
	deps, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
	if err != nil {
		return
	}
	latest := map[string]time.Time{}
	for _, d := range deps {
		if !d.IsPreview() {
			continue
		}
		slug := d.SiteSlug(p)
		if d.Status == "success" && finishedAt(d).After(latest[slug]) {
			latest[slug] = finishedAt(d)
		} else if _, seen := latest[slug]; !seen {
			latest[slug] = time.Time{}
		}
	}
	sites, ok := s.publisherSites(ctx, siteListDeadline)
	if !ok {
		s.log().Warn("preview pruning skipped", "project", p.ID, "err", errPublisherSites)
		return
	}
	var others []string
	for slug := range latest {
		if slug != keep && sites[slug] > 0 {
			others = append(others, slug)
		}
	}
	sort.Slice(others, func(i, j int) bool { return latest[others[i]].After(latest[others[j]]) })
	for i := maxLivePreviews - 1; i < len(others); i++ {
		if err := s.deleteSite(ctx, p, others[i]); err != nil {
			s.log().Warn("preview pruning failed", "slug", others[i], "err", err)
		}
	}
}

func (s *Server) reconcilePreviews(ctx context.Context) error {
	sites, ok := s.publisherSiteList(ctx, siteListDeadline)
	if !ok {
		return errPublisherSites
	}
	var previews []publishedSite
	for _, site := range sites {
		if domain.IsPreviewSlug(site.Slug) {
			previews = append(previews, site)
		}
	}
	if len(previews) == 0 {
		return nil
	}
	projects, err := s.Store.ListAllProjects(ctx)
	if err != nil {
		return err
	}
	owners := map[string]*domain.Project{}
	for _, p := range projects {
		if p.Status == "deleted" {
			continue
		}
		deps, err := s.Store.ListDeploymentsByProject(ctx, p.ID)
		if err != nil {
			return err
		}
		for _, d := range deps {
			if d.IsPreview() && (d.ReleaseID != "" || !d.Terminal()) {
				owners[d.SiteSlug(p)] = p
			}
		}
	}
	for _, site := range previews {
		p := owners[site.Slug]
		if p != nil && (p.Status == "active" || site.Paused) {
			continue
		}
		if p == nil {
			err = s.publisherCall(ctx, "delete", site.Slug, "", true)
		} else {
			err = s.publisherCall(ctx, "pause", site.Slug, "", false)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func previewBytes(p *domain.Project, deps []*domain.Deployment, sites map[string]int64, sitesOK bool) int64 {
	var total int64
	seen := map[string]bool{}
	for _, d := range deps {
		if !d.IsPreview() {
			continue
		}
		slug := d.SiteSlug(p)
		if seen[slug] {
			continue
		}
		if sitesOK {
			seen[slug] = true
			total += sites[slug]
		} else if d.Status == "success" && len(seen) < maxLivePreviews {
			seen[slug] = true
			total += d.OutputBytes
		}
	}
	return total
}
