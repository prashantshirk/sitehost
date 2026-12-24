// Package store defines persistence. Two implementations share domain logic:
// Memory (local dev/tests, zero credentials) and Postgres via pgx (production,
// Supabase). Ownership is checked in the API layer; RLS is a second layer.
package store

import (
	"context"

	"github.com/prashantshirk/sitehost/internal/domain"
)

type Store interface {
	UpsertProfile(ctx context.Context, p *domain.Profile) error
	UpdateProfile(ctx context.Context, id, name, avatarURL string) (*domain.Profile, error)
	GetProfile(ctx context.Context, id string) (*domain.Profile, error)
	GetProfileByEmail(ctx context.Context, email string) (*domain.Profile, error)
	ListProfiles(ctx context.Context) ([]*domain.Profile, error)

	CreateProject(ctx context.Context, p *domain.Project) error
	GetProject(ctx context.Context, id string) (*domain.Project, error)
	GetProjectBySlug(ctx context.Context, slug string) (*domain.Project, error)
	ListProjectsByOwner(ctx context.Context, ownerID string) ([]*domain.Project, error)
	ListAllProjects(ctx context.Context) ([]*domain.Project, error)
	UpdateProject(ctx context.Context, p *domain.Project) error
	DeleteProjectRow(ctx context.Context, id string) error

	CreateDeployment(ctx context.Context, d *domain.Deployment) error
	GetDeployment(ctx context.Context, id string) (*domain.Deployment, error)
	ListDeploymentsByProject(ctx context.Context, projectID string) ([]*domain.Deployment, error)
	ListDeploymentsByOwner(ctx context.Context, ownerID string, limit int) ([]*domain.Deployment, error)
	ListAllDeployments(ctx context.Context, limit int) ([]*domain.Deployment, error)
	UpdateDeployment(ctx context.Context, d *domain.Deployment) error
	CountDeployments(ctx context.Context) (int, error)

	EnqueueJob(ctx context.Context, j *domain.Job) error
	// ClaimNextJob atomically claims the oldest queued job (global FIFO, concurrency 1).
	ClaimNextJob(ctx context.Context, workerID string) (*domain.Job, error)
	FinishJob(ctx context.Context, jobID, state string) error
	CancelQueuedJob(ctx context.Context, deploymentID string) error
	QueuedCount(ctx context.Context) (int, error)
	// RecoverStaleJobs requeues running jobs locked before the cutoff (crash recovery).
	RecoverStaleJobs(ctx context.Context) (int, error)

	ListEnvVars(ctx context.Context, projectID string) ([]*domain.EnvVar, error)
	UpsertEnvVar(ctx context.Context, v *domain.EnvVar) error
	DeleteEnvVar(ctx context.Context, projectID, key string) error

	CreateNotification(ctx context.Context, n *domain.Notification) error
	ListNotifications(ctx context.Context, userID string) ([]*domain.Notification, error)
	MarkNotificationRead(ctx context.Context, userID, id string) error

	CreateAudit(ctx context.Context, a *domain.AuditLog) error
	ListAudit(ctx context.Context, limit int) ([]*domain.AuditLog, error)

	UpsertInstallation(ctx context.Context, i *domain.GithubInstallation) error
	GetInstallation(ctx context.Context, id string) (*domain.GithubInstallation, error)
	GetInstallationByGithubID(ctx context.Context, githubID int64) (*domain.GithubInstallation, error)
	ListInstallations(ctx context.Context, ownerID string) ([]*domain.GithubInstallation, error)
	DeleteInstallation(ctx context.Context, id string) error
	UpsertRepository(ctx context.Context, r *domain.GithubRepository) error
	GetRepository(ctx context.Context, id string) (*domain.GithubRepository, error)
	GetRepositoryByGithubID(ctx context.Context, githubRepoID int64) (*domain.GithubRepository, error)
	ListRepositories(ctx context.Context, ownerID string) ([]*domain.GithubRepository, error)
	DeleteRepository(ctx context.Context, id string) error
	UnlinkProjectRepositories(ctx context.Context, projectID string) error

	// RecordWebhookDelivery returns true if this delivery was already seen.
	RecordWebhookDelivery(ctx context.Context, deliveryID, event string) (bool, error)
	DeleteWebhookDelivery(ctx context.Context, deliveryID string) error
}
