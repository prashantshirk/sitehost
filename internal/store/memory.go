package store

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
)

// Memory is the local/test store. Data does not survive restart; that is
// documented and acceptable for local development only.
type Memory struct {
	mu            sync.Mutex
	profiles      map[string]*domain.Profile
	projects      map[string]*domain.Project
	deployments   map[string]*domain.Deployment
	jobs          []*domain.Job
	envVars       map[string]*domain.EnvVar // projectID/key
	notifications []*domain.Notification
	audit         []*domain.AuditLog
	installations map[string]*domain.GithubInstallation
	repositories  map[string]*domain.GithubRepository
	deliveries    map[string]bool
}

func NewMemory() *Memory {
	return &Memory{
		profiles: map[string]*domain.Profile{}, projects: map[string]*domain.Project{},
		deployments: map[string]*domain.Deployment{}, envVars: map[string]*domain.EnvVar{},
		installations: map[string]*domain.GithubInstallation{},
		repositories:  map[string]*domain.GithubRepository{}, deliveries: map[string]bool{},
	}
}

func cloneProfile(p *domain.Profile) *domain.Profile          { c := *p; return &c }
func cloneProject(p *domain.Project) *domain.Project          { c := *p; return &c }
func cloneDeployment(d *domain.Deployment) *domain.Deployment { c := *d; return &c }

func (m *Memory) UpsertProfile(_ context.Context, p *domain.Profile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.profiles[p.ID]; ok {
		p.CreatedAt = existing.CreatedAt
		if existing.Name != "" {
			p.Name = existing.Name
		}
		if existing.AvatarURL != "" {
			p.AvatarURL = existing.AvatarURL
		}
		// Role comes from current config/claims (revocable), but
		// suspension/deletion state is sticky unless explicitly set.
		if p.SuspendedAt == nil {
			p.SuspendedAt = existing.SuspendedAt
		}
		if p.DeletedAt == nil {
			p.DeletedAt = existing.DeletedAt
		}
	}
	p.UpdatedAt = time.Now().UTC()
	m.profiles[p.ID] = cloneProfile(p)
	return nil
}
func (m *Memory) UpdateProfile(_ context.Context, id, name, avatarURL string) (*domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.profiles[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	p.Name = name
	p.AvatarURL = avatarURL
	p.UpdatedAt = time.Now().UTC()
	return cloneProfile(p), nil
}
func (m *Memory) GetProfile(_ context.Context, id string) (*domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.profiles[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneProfile(p), nil
}
func (m *Memory) GetProfileByEmail(_ context.Context, email string) (*domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.profiles {
		if strings.EqualFold(p.Email, email) {
			return cloneProfile(p), nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *Memory) ListProfiles(_ context.Context) ([]*domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Profile{}
	for _, p := range m.profiles {
		out = append(out, cloneProfile(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) CreateProject(_ context.Context, p *domain.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.projects {
		if existing.Slug == p.Slug && existing.Status != "deleted" {
			return domain.ErrConflict
		}
	}
	m.projects[p.ID] = cloneProject(p)
	return nil
}
func (m *Memory) GetProject(_ context.Context, id string) (*domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.projects[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneProject(p), nil
}
func (m *Memory) GetProjectBySlug(_ context.Context, slug string) (*domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.projects {
		if p.Slug == slug {
			return cloneProject(p), nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *Memory) ListProjectsByOwner(_ context.Context, ownerID string) ([]*domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Project{}
	for _, p := range m.projects {
		if p.OwnerID == ownerID {
			out = append(out, cloneProject(p))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (m *Memory) ListAllProjects(_ context.Context) ([]*domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Project{}
	for _, p := range m.projects {
		out = append(out, cloneProject(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (m *Memory) UpdateProject(_ context.Context, p *domain.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.projects[p.ID]; !ok {
		return domain.ErrNotFound
	}
	if p.Status != "deleted" {
		for _, existing := range m.projects {
			if existing.ID != p.ID && existing.Status != "deleted" && existing.Slug == p.Slug {
				return domain.ErrConflict
			}
		}
	}
	p.UpdatedAt = time.Now().UTC()
	m.projects[p.ID] = cloneProject(p)
	return nil
}
func (m *Memory) DeleteProjectRow(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.projects, id)
	for k, v := range m.envVars {
		if v.ProjectID == id {
			delete(m.envVars, k)
		}
	}
	return nil
}

func (m *Memory) CreateDeployment(_ context.Context, d *domain.Deployment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.Environment == "" {
		d.Environment = domain.EnvironmentProduction
	}
	m.deployments[d.ID] = cloneDeployment(d)
	return nil
}
func (m *Memory) GetDeployment(_ context.Context, id string) (*domain.Deployment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.deployments[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneDeployment(d), nil
}
func (m *Memory) ListDeploymentsByProject(_ context.Context, projectID string) ([]*domain.Deployment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Deployment{}
	for _, d := range m.deployments {
		if d.ProjectID == projectID {
			out = append(out, cloneDeployment(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (m *Memory) ListDeploymentsByOwner(_ context.Context, ownerID string, limit int) ([]*domain.Deployment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Deployment{}
	for _, d := range m.deployments {
		if p, ok := m.projects[d.ProjectID]; ok && p.OwnerID == ownerID && p.Status != "deleted" {
			out = append(out, cloneDeployment(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func (m *Memory) ListAllDeployments(_ context.Context, limit int) ([]*domain.Deployment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Deployment{}
	for _, d := range m.deployments {
		out = append(out, cloneDeployment(d))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func (m *Memory) UpdateDeployment(_ context.Context, d *domain.Deployment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.deployments[d.ID]; !ok {
		return domain.ErrNotFound
	}
	m.deployments[d.ID] = cloneDeployment(d)
	return nil
}
func (m *Memory) CountDeployments(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.deployments), nil
}

func (m *Memory) EnqueueJob(_ context.Context, j *domain.Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *j
	m.jobs = append(m.jobs, &c)
	return nil
}
func (m *Memory) ClaimNextJob(_ context.Context, workerID string) (*domain.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Global concurrency 1: never claim while another job runs.
	for _, j := range m.jobs {
		if j.State == "running" {
			return nil, domain.ErrNotFound
		}
	}
	var oldest *domain.Job
	for _, j := range m.jobs {
		if j.State == "queued" && (oldest == nil || j.CreatedAt.Before(oldest.CreatedAt)) {
			oldest = j
		}
	}
	if oldest == nil {
		return nil, domain.ErrNotFound
	}
	now := time.Now().UTC()
	oldest.State = "running"
	oldest.LockedAt = &now
	oldest.LockedBy = workerID
	oldest.Attempts++
	c := *oldest
	return &c, nil
}
func (m *Memory) FinishJob(_ context.Context, jobID, state string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == jobID {
			j.State = state
			return nil
		}
	}
	return domain.ErrNotFound
}
func (m *Memory) CancelQueuedJob(_ context.Context, deploymentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.DeploymentID == deploymentID && j.State == "queued" {
			j.State = "cancelled"
			return nil
		}
	}
	return domain.ErrNotFound
}
func (m *Memory) QueuedCount(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, j := range m.jobs {
		if j.State == "queued" || j.State == "running" {
			n++
		}
	}
	return n, nil
}
func (m *Memory) RecoverStaleJobs(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	cutoff := time.Now().Add(-30 * time.Minute)
	for _, j := range m.jobs {
		if j.State == "running" && j.LockedAt != nil && j.LockedAt.Before(cutoff) {
			j.State = "queued"
			j.LockedAt = nil
			j.LockedBy = ""
			// Reset deployment too, else processJob cancels non-queued.
			if d, ok := m.deployments[j.DeploymentID]; ok && !d.Terminal() {
				d.Status = "queued"
				d.StartedAt = nil
			}
			n++
		}
	}
	return n, nil
}

func (m *Memory) ListEnvVars(_ context.Context, projectID string) ([]*domain.EnvVar, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.EnvVar{}
	for _, v := range m.envVars {
		if v.ProjectID == projectID {
			c := *v
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
func (m *Memory) UpsertEnvVar(_ context.Context, v *domain.EnvVar) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := v.ProjectID + "/" + v.Key
	if existing, ok := m.envVars[key]; ok {
		v.ID = existing.ID
		v.CreatedAt = existing.CreatedAt
	}
	v.UpdatedAt = time.Now().UTC()
	c := *v
	m.envVars[key] = &c
	return nil
}
func (m *Memory) DeleteEnvVar(_ context.Context, projectID, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.envVars, projectID+"/"+key)
	return nil
}

func (m *Memory) CreateNotification(_ context.Context, n *domain.Notification) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *n
	m.notifications = append(m.notifications, &c)
	return nil
}
func (m *Memory) ListNotifications(_ context.Context, userID string) ([]*domain.Notification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.Notification{}
	for _, n := range m.notifications {
		if n.UserID == userID {
			c := *n
			c.Read = c.ReadAt != nil
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (m *Memory) MarkNotificationRead(_ context.Context, userID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.notifications {
		if n.ID == id && n.UserID == userID {
			now := time.Now().UTC()
			n.ReadAt = &now
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *Memory) CreateAudit(_ context.Context, a *domain.AuditLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *a
	m.audit = append(m.audit, &c)
	return nil
}
func (m *Memory) ListAudit(_ context.Context, limit int) ([]*domain.AuditLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.AuditLog{}
	for i := len(m.audit) - 1; i >= 0; i-- {
		c := *m.audit[i]
		out = append(out, &c)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) UpsertInstallation(_ context.Context, i *domain.GithubInstallation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.installations {
		if existing.InstallationID == i.InstallationID {
			if existing.OwnerID != i.OwnerID {
				return domain.ErrConflict // never transfer ownership
			}
			i.ID = existing.ID
			i.CreatedAt = existing.CreatedAt
		}
	}
	c := *i
	m.installations[i.ID] = &c
	return nil
}
func (m *Memory) GetInstallation(_ context.Context, id string) (*domain.GithubInstallation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.installations[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	c := *i
	return &c, nil
}
func (m *Memory) GetInstallationByGithubID(_ context.Context, githubID int64) (*domain.GithubInstallation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, i := range m.installations {
		if i.InstallationID == githubID {
			c := *i
			return &c, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *Memory) ListInstallations(_ context.Context, ownerID string) ([]*domain.GithubInstallation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.GithubInstallation{}
	for _, i := range m.installations {
		if i.OwnerID == ownerID {
			c := *i
			out = append(out, &c)
		}
	}
	return out, nil
}
func (m *Memory) DeleteInstallation(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.installations, id)
	for repoID, r := range m.repositories {
		if r.InstallationID == id {
			delete(m.repositories, repoID)
		}
	}
	return nil
}
func (m *Memory) UpsertRepository(_ context.Context, r *domain.GithubRepository) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.repositories {
		if existing.GithubRepoID == r.GithubRepoID {
			if existing.OwnerID != r.OwnerID {
				return domain.ErrConflict // never transfer ownership
			}
			r.ID = existing.ID
			r.CreatedAt = existing.CreatedAt
			if r.ProjectID == "" {
				r.ProjectID = existing.ProjectID
			}
			if r.ProductionBranch == "" {
				r.ProductionBranch = existing.ProductionBranch
			}
		}
	}
	c := *r
	m.repositories[r.ID] = &c
	return nil
}
func (m *Memory) GetRepository(_ context.Context, id string) (*domain.GithubRepository, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.repositories[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	c := *r
	return &c, nil
}
func (m *Memory) GetRepositoryByGithubID(_ context.Context, githubRepoID int64) (*domain.GithubRepository, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.repositories {
		if r.GithubRepoID == githubRepoID {
			c := *r
			return &c, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *Memory) ListRepositories(_ context.Context, ownerID string) ([]*domain.GithubRepository, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*domain.GithubRepository{}
	for _, r := range m.repositories {
		if r.OwnerID == ownerID {
			c := *r
			out = append(out, &c)
		}
	}
	return out, nil
}
func (m *Memory) UnlinkProjectRepositories(_ context.Context, projectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.repositories {
		if r.ProjectID == projectID {
			r.ProjectID = ""
		}
	}
	return nil
}
func (m *Memory) DeleteRepository(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.repositories, id)
	return nil
}
func (m *Memory) RecordWebhookDelivery(_ context.Context, deliveryID, event string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deliveries[deliveryID] {
		return true, nil
	}
	m.deliveries[deliveryID] = true
	return false, nil
}

func (m *Memory) DeleteWebhookDelivery(_ context.Context, deliveryID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.deliveries, deliveryID)
	return nil
}
