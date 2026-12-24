package store

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/prashantshirk/sitehost/internal/domain"
)

// Postgres is the production store (Supabase Postgres via pgx).
// The API connects with a server-only role; RLS protects direct client access.
type Postgres struct{ pool *pgxpool.Pool }

func NewPostgres(ctx context.Context, url string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

func (s *Postgres) Close() { s.pool.Close() }

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

const profileCols = `id,email,name,avatar_url,role,email_verified,suspended_at,deleted_at,created_at,updated_at`

func scanProfile(row pgx.Row) (*domain.Profile, error) {
	var p domain.Profile
	err := row.Scan(&p.ID, &p.Email, &p.Name, &p.AvatarURL, &p.Role, &p.EmailVerified, &p.SuspendedAt, &p.DeletedAt, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &p, nil
}

func (s *Postgres) UpsertProfile(ctx context.Context, p *domain.Profile) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO profiles (id,email,name,avatar_url,role,email_verified,suspended_at,deleted_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET email=EXCLUDED.email,
		  name=CASE WHEN profiles.name = '' THEN EXCLUDED.name ELSE profiles.name END,
		  avatar_url=CASE WHEN profiles.avatar_url = '' THEN EXCLUDED.avatar_url ELSE profiles.avatar_url END,
		  email_verified=EXCLUDED.email_verified, role=EXCLUDED.role,
		  suspended_at=COALESCE(EXCLUDED.suspended_at, profiles.suspended_at),
		  deleted_at=COALESCE(EXCLUDED.deleted_at, profiles.deleted_at),
		  updated_at=now()`, p.ID, p.Email, p.Name, p.AvatarURL, p.Role, p.EmailVerified, p.SuspendedAt, p.DeletedAt)
	return err
}
func (s *Postgres) UpdateProfile(ctx context.Context, id, name, avatarURL string) (*domain.Profile, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE profiles SET name=$2, avatar_url=$3, updated_at=now() WHERE id=$1`, id, name, avatarURL)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.ErrNotFound
	}
	return s.GetProfile(ctx, id)
}
func (s *Postgres) GetProfile(ctx context.Context, id string) (*domain.Profile, error) {
	return scanProfile(s.pool.QueryRow(ctx, `SELECT `+profileCols+` FROM profiles WHERE id=$1`, id))
}
func (s *Postgres) GetProfileByEmail(ctx context.Context, email string) (*domain.Profile, error) {
	return scanProfile(s.pool.QueryRow(ctx, `SELECT `+profileCols+` FROM profiles WHERE lower(email)=lower($1)`, email))
}
func (s *Postgres) ListProfiles(ctx context.Context) ([]*domain.Profile, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+profileCols+` FROM profiles ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Profile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

const projectCols = `id,owner_id,name,slug,framework,root_dir,package_manager,node_version,spa_fallback,status,storage_bytes,current_deployment_id,deleted_at,created_at,updated_at,quota_storage_bytes_override,preview_deployments`

func scanProject(row pgx.Row) (*domain.Project, error) {
	var p domain.Project
	var fw string
	var current *string
	err := row.Scan(&p.ID, &p.OwnerID, &p.Name, &p.Slug, &fw, &p.RootDir, &p.PackageManager, &p.NodeVersion, &p.SPAFallback, &p.Status, &p.StorageBytes, &current, &p.DeletedAt, &p.CreatedAt, &p.UpdatedAt, &p.QuotaStorageOverride, &p.PreviewDeployments)
	if err != nil {
		return nil, mapErr(err)
	}
	p.Framework = domain.Framework(fw)
	if current != nil {
		p.CurrentDeploymentID = *current
	}
	return &p, nil
}

func (s *Postgres) enrichProject(ctx context.Context, p *domain.Project) {
	var repoID, fullName, branch *string
	err := s.pool.QueryRow(ctx, `SELECT id::text, full_name, production_branch FROM github_repositories WHERE project_id=$1 LIMIT 1`, p.ID).Scan(&repoID, &fullName, &branch)
	if err == nil {
		if repoID != nil {
			p.GithubRepoID = *repoID
		}
		if fullName != nil {
			p.GithubRepoFullName = *fullName
		}
		if branch != nil {
			p.ProductionBranch = *branch
		}
	}
}

func (s *Postgres) CreateProject(ctx context.Context, p *domain.Project) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO projects (id,owner_id,name,slug,framework,root_dir,package_manager,node_version,spa_fallback,status,preview_deployments)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		p.ID, p.OwnerID, p.Name, p.Slug, string(p.Framework), p.RootDir, p.PackageManager, p.NodeVersion, p.SPAFallback, p.Status, p.PreviewDeployments)
	if err != nil && isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func isUniqueViolation(err error) bool {
	type sqlStater interface{ SQLState() string }
	var st sqlStater
	return errors.As(err, &st) && st.SQLState() == "23505"
}

func (s *Postgres) GetProject(ctx context.Context, id string) (*domain.Project, error) {
	p, err := scanProject(s.pool.QueryRow(ctx, `SELECT `+projectCols+` FROM projects WHERE id=$1`, id))
	if err == nil {
		s.enrichProject(ctx, p)
	}
	return p, err
}
func (s *Postgres) GetProjectBySlug(ctx context.Context, slug string) (*domain.Project, error) {
	p, err := scanProject(s.pool.QueryRow(ctx, `SELECT `+projectCols+` FROM projects WHERE slug=$1`, slug))
	if err == nil {
		s.enrichProject(ctx, p)
	}
	return p, err
}
func (s *Postgres) listProjects(ctx context.Context, query string, args ...any) ([]*domain.Project, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range out {
		s.enrichProject(ctx, p)
	}
	return out, nil
}
func (s *Postgres) ListProjectsByOwner(ctx context.Context, ownerID string) ([]*domain.Project, error) {
	return s.listProjects(ctx, `SELECT `+projectCols+` FROM projects WHERE owner_id=$1 ORDER BY created_at DESC`, ownerID)
}
func (s *Postgres) ListAllProjects(ctx context.Context) ([]*domain.Project, error) {
	return s.listProjects(ctx, `SELECT `+projectCols+` FROM projects ORDER BY created_at DESC`)
}
func (s *Postgres) UpdateProject(ctx context.Context, p *domain.Project) error {
	var current any
	if p.CurrentDeploymentID != "" {
		current = p.CurrentDeploymentID
	}
	tag, err := s.pool.Exec(ctx, `UPDATE projects SET name=$2,framework=$3,root_dir=$4,package_manager=$5,node_version=$6,spa_fallback=$7,status=$8,storage_bytes=$9,current_deployment_id=$10,deleted_at=$11,quota_storage_bytes_override=$12,preview_deployments=$13,updated_at=now() WHERE id=$1`,
		p.ID, p.Name, string(p.Framework), p.RootDir, p.PackageManager, p.NodeVersion, p.SPAFallback, p.Status, p.StorageBytes, current, p.DeletedAt, p.QuotaStorageOverride, p.PreviewDeployments)
	if err != nil && isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}
func (s *Postgres) DeleteProjectRow(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, id)
	return err
}

const deploymentCols = `id,project_id,source,status,commit_sha,branch,framework,output_bytes,error_summary,release_id,COALESCE(rollback_of_deployment_id::text,''),COALESCE(source_path,''),queued_at,started_at,finished_at,created_at,environment,COALESCE(commit_message,''),COALESCE(commit_author,'')`

func scanDeployment(row pgx.Row) (*domain.Deployment, error) {
	var d domain.Deployment
	var fw string
	var sha, branch, errSummary, release *string
	err := row.Scan(&d.ID, &d.ProjectID, &d.Source, &d.Status, &sha, &branch, &fw, &d.OutputBytes, &errSummary, &release, &d.TargetDeploymentID, &d.SourcePath, &d.QueuedAt, &d.StartedAt, &d.FinishedAt, &d.CreatedAt, &d.Environment, &d.CommitMessage, &d.CommitAuthor)
	if err != nil {
		return nil, mapErr(err)
	}
	d.Framework = domain.Framework(fw)
	if sha != nil {
		d.CommitSHA = *sha
	}
	if branch != nil {
		d.Branch = *branch
	}
	if errSummary != nil {
		d.ErrorSummary = *errSummary
	}
	if release != nil {
		d.ReleaseID = *release
	}
	return &d, nil
}

func (s *Postgres) CreateDeployment(ctx context.Context, d *domain.Deployment) error {
	if d.Environment == "" {
		d.Environment = domain.EnvironmentProduction
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO deployments (id,project_id,source,status,commit_sha,branch,framework,queued_at,rollback_of_deployment_id,source_path,environment,commit_message,commit_author)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),$7,$8,NULLIF($9,'')::uuid,NULLIF($10,''),$11,NULLIF($12,''),NULLIF($13,''))`,
		d.ID, d.ProjectID, d.Source, d.Status, d.CommitSHA, d.Branch, string(d.Framework), d.QueuedAt, d.TargetDeploymentID, d.SourcePath, d.Environment, d.CommitMessage, d.CommitAuthor)
	return err
}
func (s *Postgres) GetDeployment(ctx context.Context, id string) (*domain.Deployment, error) {
	return scanDeployment(s.pool.QueryRow(ctx, `SELECT `+deploymentCols+` FROM deployments WHERE id=$1`, id))
}
func (s *Postgres) listDeployments(ctx context.Context, query string, args ...any) ([]*domain.Deployment, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Deployment{}
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Postgres) ListDeploymentsByProject(ctx context.Context, projectID string) ([]*domain.Deployment, error) {
	return s.listDeployments(ctx, `SELECT `+deploymentCols+` FROM deployments WHERE project_id=$1 ORDER BY created_at DESC`, projectID)
}
func (s *Postgres) ListDeploymentsByOwner(ctx context.Context, ownerID string, limit int) ([]*domain.Deployment, error) {
	return s.listDeployments(ctx, `SELECT `+deploymentCols+` FROM deployments WHERE project_id IN (SELECT id FROM projects WHERE owner_id=$1 AND status<>'deleted') ORDER BY created_at DESC LIMIT $2`, ownerID, limit)
}
func (s *Postgres) ListAllDeployments(ctx context.Context, limit int) ([]*domain.Deployment, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.listDeployments(ctx, `SELECT `+deploymentCols+` FROM deployments ORDER BY created_at DESC LIMIT $1`, limit)
}
func (s *Postgres) UpdateDeployment(ctx context.Context, d *domain.Deployment) error {
	if len(d.ErrorSummary) > 1900 {
		d.ErrorSummary = d.ErrorSummary[:1900]
	}
	tag, err := s.pool.Exec(ctx, `UPDATE deployments SET status=$2,commit_sha=NULLIF($3,''),branch=NULLIF($4,''),output_bytes=$5,error_summary=NULLIF($6,''),release_id=NULLIF($7,'')::uuid,started_at=$8,finished_at=$9,source_path=NULLIF($10,''),commit_message=NULLIF($11,''),commit_author=NULLIF($12,'') WHERE id=$1`,
		d.ID, d.Status, d.CommitSHA, d.Branch, d.OutputBytes, d.ErrorSummary, d.ReleaseID, d.StartedAt, d.FinishedAt, d.SourcePath, d.CommitMessage, d.CommitAuthor)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}
func (s *Postgres) CountDeployments(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM deployments`).Scan(&n)
	return n, err
}

func (s *Postgres) EnqueueJob(ctx context.Context, j *domain.Job) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO deployment_jobs (id,deployment_id,state,created_at) VALUES ($1,$2,'queued',$3)`, j.ID, j.DeploymentID, j.CreatedAt)
	return err
}
func (s *Postgres) ClaimNextJob(ctx context.Context, workerID string) (*domain.Job, error) {
	// Single global worker: advisory lock + FIFO claim in one statement.
	var j domain.Job
	err := s.pool.QueryRow(ctx, `
		WITH lock AS (SELECT pg_try_advisory_xact_lock(424242) AS ok),
		next AS (
		  SELECT id FROM deployment_jobs, lock
		  WHERE lock.ok AND state='queued'
		    AND NOT EXISTS (SELECT 1 FROM deployment_jobs WHERE state='running')
		  ORDER BY seq ASC LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		UPDATE deployment_jobs j SET state='running', locked_at=now(), locked_by=$1, attempts=attempts+1
		FROM next WHERE j.id=next.id
		RETURNING j.id, j.deployment_id, j.state, j.attempts, j.locked_at, j.locked_by, j.created_at`, workerID).
		Scan(&j.ID, &j.DeploymentID, &j.State, &j.Attempts, &j.LockedAt, &j.LockedBy, &j.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &j, nil
}
func (s *Postgres) FinishJob(ctx context.Context, jobID, state string) error {
	_, err := s.pool.Exec(ctx, `UPDATE deployment_jobs SET state=$2 WHERE id=$1`, jobID, state)
	return err
}
func (s *Postgres) CancelQueuedJob(ctx context.Context, deploymentID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE deployment_jobs SET state='cancelled' WHERE deployment_id=$1 AND state='queued'`, deploymentID)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}
func (s *Postgres) QueuedCount(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM deployment_jobs WHERE state IN ('queued','running')`).Scan(&n)
	return n, err
}
func (s *Postgres) RecoverStaleJobs(ctx context.Context) (int, error) {
	tag, err := s.pool.Exec(ctx, `WITH stale AS (
		  UPDATE deployment_jobs SET state='queued', locked_at=NULL, locked_by=NULL
		  WHERE state='running' AND locked_at < now() - interval '30 minutes'
		  RETURNING deployment_id)
		UPDATE deployments d SET status='queued', started_at=NULL
		FROM stale WHERE d.id = stale.deployment_id
		  AND d.status IN ('building','publishing')`)
	return int(tag.RowsAffected()), err
}

func (s *Postgres) ListEnvVars(ctx context.Context, projectID string) ([]*domain.EnvVar, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,project_id,key,nonce,value_ciphertext,created_at,updated_at FROM project_env_vars WHERE project_id=$1 ORDER BY key`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.EnvVar{}
	for rows.Next() {
		var v domain.EnvVar
		var nonce, ciphertext []byte
		if err := rows.Scan(&v.ID, &v.ProjectID, &v.Key, &nonce, &ciphertext, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		// Domain ciphertext is base64(nonce||ciphertext); DB stores them split.
		v.Ciphertext = base64.StdEncoding.EncodeToString(append(nonce, ciphertext...))
		out = append(out, &v)
	}
	return out, rows.Err()
}
func (s *Postgres) UpsertEnvVar(ctx context.Context, v *domain.EnvVar) error {
	raw, err := base64.StdEncoding.DecodeString(v.Ciphertext)
	if err != nil || len(raw) < 13 {
		return errors.New("invalid env ciphertext")
	}
	nonce, ciphertext := raw[:12], raw[12:]
	return s.pool.QueryRow(ctx, `INSERT INTO project_env_vars (id,project_id,key,value_ciphertext,nonce)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (project_id,key) DO UPDATE SET value_ciphertext=EXCLUDED.value_ciphertext, nonce=EXCLUDED.nonce, updated_at=now()
		RETURNING id`, v.ID, v.ProjectID, v.Key, ciphertext, nonce).Scan(&v.ID)
}
func (s *Postgres) DeleteEnvVar(ctx context.Context, projectID, key string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM project_env_vars WHERE project_id=$1 AND key=$2`, projectID, key)
	return err
}

func (s *Postgres) CreateNotification(ctx context.Context, n *domain.Notification) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO notifications (id,user_id,type,title,body) VALUES ($1,$2,$3,$4,$5)`, n.ID, n.UserID, n.Type, n.Title, n.Body)
	return err
}
func (s *Postgres) ListNotifications(ctx context.Context, userID string) ([]*domain.Notification, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,user_id,type,title,body,read_at,created_at FROM notifications WHERE user_id=$1 ORDER BY created_at DESC LIMIT 100`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Notification{}
	for rows.Next() {
		var n domain.Notification
		if err := rows.Scan(&n.ID, &n.UserID, &n.Type, &n.Title, &n.Body, &n.ReadAt, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.Read = n.ReadAt != nil
		out = append(out, &n)
	}
	return out, rows.Err()
}
func (s *Postgres) MarkNotificationRead(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE id=$1 AND user_id=$2`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (s *Postgres) CreateAudit(ctx context.Context, a *domain.AuditLog) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO audit_logs (id,actor_id,action,target_type,target_id,metadata)
		VALUES ($1,NULLIF($2,'')::uuid,$3,$4,$5,COALESCE(NULLIF($6,'')::jsonb,'{}'::jsonb))`, a.ID, a.ActorID, a.Action, a.TargetType, a.TargetID, a.Metadata)
	return err
}
func (s *Postgres) ListAudit(ctx context.Context, limit int) ([]*domain.AuditLog, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id,COALESCE(actor_id::text,''),action,target_type,COALESCE(target_id,''),COALESCE(metadata::text,''),created_at FROM audit_logs ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.AuditLog{}
	for rows.Next() {
		var a domain.AuditLog
		if err := rows.Scan(&a.ID, &a.ActorID, &a.Action, &a.TargetType, &a.TargetID, &a.Metadata, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Postgres) UpsertInstallation(ctx context.Context, i *domain.GithubInstallation) error {
	err := s.pool.QueryRow(ctx, `INSERT INTO github_installations (id,owner_id,installation_id,account_login)
		VALUES ($1,$2,$3,$4) ON CONFLICT (installation_id) DO UPDATE SET account_login=EXCLUDED.account_login WHERE github_installations.owner_id=EXCLUDED.owner_id
		RETURNING id`, i.ID, i.OwnerID, i.InstallationID, i.AccountLogin).Scan(&i.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrConflict
	}
	return err
}
func scanInstallation(row pgx.Row) (*domain.GithubInstallation, error) {
	var i domain.GithubInstallation
	err := row.Scan(&i.ID, &i.OwnerID, &i.InstallationID, &i.AccountLogin, &i.SuspendedAt, &i.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &i, nil
}

const installationCols = `id,owner_id,installation_id,account_login,suspended_at,created_at`

func (s *Postgres) GetInstallation(ctx context.Context, id string) (*domain.GithubInstallation, error) {
	return scanInstallation(s.pool.QueryRow(ctx, `SELECT `+installationCols+` FROM github_installations WHERE id=$1`, id))
}
func (s *Postgres) GetInstallationByGithubID(ctx context.Context, githubID int64) (*domain.GithubInstallation, error) {
	return scanInstallation(s.pool.QueryRow(ctx, `SELECT `+installationCols+` FROM github_installations WHERE installation_id=$1`, githubID))
}
func (s *Postgres) ListInstallations(ctx context.Context, ownerID string) ([]*domain.GithubInstallation, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+installationCols+` FROM github_installations WHERE owner_id=$1`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.GithubInstallation{}
	for rows.Next() {
		i, err := scanInstallation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (s *Postgres) DeleteInstallation(ctx context.Context, id string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM github_repositories WHERE installation_id=$1`, id); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM github_installations WHERE id=$1`, id)
	return err
}

const repoCols = `r.id,r.installation_id,i.installation_id,r.owner_id,r.github_repo_id,r.full_name,r.default_branch,r.production_branch,COALESCE(r.project_id::text,''),r.created_at`

func scanRepo(row pgx.Row) (*domain.GithubRepository, error) {
	var r domain.GithubRepository
	err := row.Scan(&r.ID, &r.InstallationID, &r.GithubInstallationID, &r.OwnerID, &r.GithubRepoID, &r.FullName, &r.DefaultBranch, &r.ProductionBranch, &r.ProjectID, &r.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &r, nil
}
func (s *Postgres) UpsertRepository(ctx context.Context, r *domain.GithubRepository) error {
	var project any
	if r.ProjectID != "" {
		project = r.ProjectID
	}
	return s.pool.QueryRow(ctx, `INSERT INTO github_repositories (id,installation_id,owner_id,github_repo_id,full_name,default_branch,production_branch,project_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (github_repo_id) DO UPDATE SET full_name=EXCLUDED.full_name, default_branch=EXCLUDED.default_branch,
		  production_branch=COALESCE(NULLIF(EXCLUDED.production_branch,''), github_repositories.production_branch),
		  project_id=COALESCE(EXCLUDED.project_id, github_repositories.project_id)
		  WHERE github_repositories.owner_id=EXCLUDED.owner_id
		RETURNING id`, r.ID, r.InstallationID, r.OwnerID, r.GithubRepoID, r.FullName, r.DefaultBranch, r.ProductionBranch, project).Scan(&r.ID)
}
func (s *Postgres) GetRepository(ctx context.Context, id string) (*domain.GithubRepository, error) {
	return scanRepo(s.pool.QueryRow(ctx, `SELECT `+repoCols+` FROM github_repositories r JOIN github_installations i ON i.id=r.installation_id WHERE r.id=$1`, id))
}
func (s *Postgres) GetRepositoryByGithubID(ctx context.Context, githubRepoID int64) (*domain.GithubRepository, error) {
	return scanRepo(s.pool.QueryRow(ctx, `SELECT `+repoCols+` FROM github_repositories r JOIN github_installations i ON i.id=r.installation_id WHERE r.github_repo_id=$1`, githubRepoID))
}
func (s *Postgres) ListRepositories(ctx context.Context, ownerID string) ([]*domain.GithubRepository, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+repoCols+` FROM github_repositories r JOIN github_installations i ON i.id=r.installation_id WHERE r.owner_id=$1`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.GithubRepository{}
	for rows.Next() {
		r, err := scanRepo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *Postgres) UnlinkProjectRepositories(ctx context.Context, projectID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE github_repositories SET project_id=NULL WHERE project_id=$1`, projectID)
	return err
}
func (s *Postgres) DeleteRepository(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM github_repositories WHERE id=$1`, id)
	return err
}
func (s *Postgres) RecordWebhookDelivery(ctx context.Context, deliveryID, event string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO webhook_deliveries (delivery_id,event) VALUES ($1,$2) ON CONFLICT DO NOTHING`, deliveryID, event)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 0, nil
}

var _ = time.Now

func (s *Postgres) DeleteWebhookDelivery(ctx context.Context, deliveryID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM webhook_deliveries WHERE delivery_id=$1`, deliveryID)
	return err
}
