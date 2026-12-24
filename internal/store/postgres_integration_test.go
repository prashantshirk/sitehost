package store

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/prashantshirk/sitehost/internal/domain"
)

// Integration test against a disposable Postgres. Set
// SITEHOST_TEST_DATABASE_URL=postgres://postgres@127.0.0.1:15432/postgres
// Migrations are applied from database/migrations (goose Up sections).
func TestPostgresMigrationsAndStore(t *testing.T) {
	url := os.Getenv("SITEHOST_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("SITEHOST_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	files, _ := filepath.Glob("../../database/migrations/*.sql")
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatal("no migrations found")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		up := strings.Split(string(raw), "-- +goose Down")[0]
		up = strings.ReplaceAll(up, "-- +goose Up", "")
		up = strings.ReplaceAll(up, "-- +goose StatementBegin", "")
		up = strings.ReplaceAll(up, "-- +goose StatementEnd", "")
		if _, err := pool.Exec(ctx, up); err != nil {
			t.Fatalf("migration %s: %v", filepath.Base(f), err)
		}
	}

	// RLS enabled on all platform tables.
	var rlsCount int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname='public' AND rowsecurity`).Scan(&rlsCount)
	if err != nil || rlsCount < 10 {
		t.Fatalf("RLS tables=%d err=%v", rlsCount, err)
	}
	// No direct-write policies for authenticated (SELECT-only design).
	var writePolicies int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_policies WHERE schemaname='public'
		AND 'authenticated' = ANY(roles) AND cmd IN ('INSERT','DELETE')`).Scan(&writePolicies)
	if err != nil || writePolicies != 0 {
		t.Fatalf("authenticated write policies=%d err=%v", writePolicies, err)
	}

	st, err := NewPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	userID := domain.NewID()
	// Stub auth user (FK target) as Supabase would create.
	if _, err := pool.Exec(ctx, `INSERT INTO auth.users (id) VALUES ($1) ON CONFLICT DO NOTHING`, userID); err != nil {
		t.Fatal(err)
	}
	profile := &domain.Profile{ID: userID, Email: "pg@example.com", Name: "PG", Role: "user", EmailVerified: true, CreatedAt: time.Now().UTC()}
	if err := st.UpsertProfile(ctx, profile); err != nil {
		t.Fatal(err)
	}
	project := &domain.Project{
		ID: domain.NewID(), OwnerID: userID, Name: "PG Site", Slug: "pg-site",
		Framework: domain.FrameworkPlain, RootDir: ".", PackageManager: "npm",
		NodeVersion: "22", SPAFallback: true, Status: "active",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := st.CreateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	// Slug conflict.
	dup := *project
	dup.ID = domain.NewID()
	if err := st.CreateProject(ctx, &dup); err != domain.ErrConflict {
		t.Fatalf("slug conflict err=%v", err)
	}
	// Deployment with rollback target + source path persistence (H2).
	target := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "zip", Status: "queued",
		Framework: domain.FrameworkPlain, QueuedAt: time.Now().UTC(), CreatedAt: time.Now().UTC(),
		SourcePath: "/tmp/uploads/x.zip",
	}
	if err := st.CreateDeployment(ctx, target); err != nil {
		t.Fatal(err)
	}
	rollback := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "rollback", Status: "queued",
		Framework: domain.FrameworkPlain, QueuedAt: time.Now().UTC(), CreatedAt: time.Now().UTC(),
		TargetDeploymentID: target.ID,
	}
	if err := st.CreateDeployment(ctx, rollback); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.GetDeployment(ctx, rollback.ID)
	if err != nil || loaded.TargetDeploymentID != target.ID {
		t.Fatalf("rollback target=%q err=%v", loaded.TargetDeploymentID, err)
	}
	loadedTarget, _ := st.GetDeployment(ctx, target.ID)
	if loadedTarget.SourcePath != "/tmp/uploads/x.zip" {
		t.Fatalf("source path=%q", loadedTarget.SourcePath)
	}
	project.PreviewDeployments = true
	if err := st.UpdateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	loadedProject, err := st.GetProject(ctx, project.ID)
	if err != nil || !loadedProject.PreviewDeployments {
		t.Fatalf("preview flag not persisted: %+v err=%v", loadedProject, err)
	}
	preview := &domain.Deployment{
		ID: domain.NewID(), ProjectID: project.ID, Source: "github", Status: "queued",
		Environment: domain.EnvironmentPreview, Branch: "feature/x", CommitMessage: "first", CommitAuthor: "Ada",
		Framework: domain.FrameworkPlain, QueuedAt: time.Now().UTC(), CreatedAt: time.Now().UTC(),
	}
	if err := st.CreateDeployment(ctx, preview); err != nil {
		t.Fatal(err)
	}
	preview.CommitMessage, preview.CommitSHA = "second", strings.Repeat("a", 40)
	if err := st.UpdateDeployment(ctx, preview); err != nil {
		t.Fatal(err)
	}
	owned, err := st.ListDeploymentsByOwner(ctx, userID, 100)
	if err != nil || len(owned) != 3 {
		t.Fatalf("owned deployments=%d err=%v", len(owned), err)
	}
	for _, d := range owned {
		if d.ID == preview.ID && (!d.IsPreview() || d.CommitMessage != "second" || d.CommitAuthor != "Ada" || d.CommitSHA != preview.CommitSHA) {
			t.Fatalf("preview round trip=%+v", d)
		}
		if d.ID == target.ID && d.Environment != domain.EnvironmentProduction {
			t.Fatalf("default environment=%q", d.Environment)
		}
	}
	if others, err := st.ListDeploymentsByOwner(ctx, domain.NewID(), 100); err != nil || len(others) != 0 {
		t.Fatalf("other owner sees %d deployments err=%v", len(others), err)
	}
	// FIFO claim.
	job := &domain.Job{ID: domain.NewID(), DeploymentID: target.ID, State: "queued", CreatedAt: time.Now().UTC()}
	if err := st.EnqueueJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := st.ClaimNextJob(ctx, "test-worker")
	if err != nil || claimed.DeploymentID != target.ID {
		t.Fatalf("claim=%v err=%v", claimed, err)
	}
	// Second claim blocked while one runs (concurrency 1).
	job2 := &domain.Job{ID: domain.NewID(), DeploymentID: rollback.ID, State: "queued", CreatedAt: time.Now().UTC()}
	st.EnqueueJob(ctx, job2)
	if _, err := st.ClaimNextJob(ctx, "test-worker"); err == nil {
		t.Fatal("second concurrent claim succeeded")
	}
	// Env var bytea/nonce round-trip via a real ciphertext shape.
	v := &domain.EnvVar{ID: domain.NewID(), ProjectID: project.ID, Key: "VITE_X",
		Ciphertext: "AAAAAAAAAAAAAAAAAAAAAA==AAAAAAAAAAAAAAAAAAAAAA==", CreatedAt: time.Now().UTC()}
	// Use a valid base64 nonce||ct instead:
	v.Ciphertext = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	if err := st.UpsertEnvVar(ctx, v); err != nil {
		t.Fatal(err)
	}
	vars, err := st.ListEnvVars(ctx, project.ID)
	if err != nil || len(vars) != 1 || vars[0].Ciphertext != v.Ciphertext {
		t.Fatalf("env round trip vars=%v err=%v", vars, err)
	}
	// Webhook dedupe.
	seen, _ := st.RecordWebhookDelivery(ctx, "delivery-1", "push")
	if seen {
		t.Fatal("first delivery marked seen")
	}
	seen, _ = st.RecordWebhookDelivery(ctx, "delivery-1", "push")
	if !seen {
		t.Fatal("duplicate delivery not detected")
	}
	// UpsertRepository updates production_branch and project_id when provided.
	inst := &domain.GithubInstallation{
		ID: domain.NewID(), OwnerID: userID, InstallationID: 777, AccountLogin: "pg-user", CreatedAt: time.Now().UTC(),
	}
	if err := st.UpsertInstallation(ctx, inst); err != nil {
		t.Fatal(err)
	}
	repo := &domain.GithubRepository{
		ID: domain.NewID(), InstallationID: inst.ID, GithubInstallationID: 777,
		OwnerID: userID, GithubRepoID: 888, FullName: "pg-user/site",
		DefaultBranch: "main", ProductionBranch: "main", ProjectID: project.ID, CreatedAt: time.Now().UTC(),
	}
	if err := st.UpsertRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	project2 := &domain.Project{
		ID: domain.NewID(), OwnerID: userID, Name: "PG Site 2", Slug: "pg-site-2",
		Framework: domain.FrameworkPlain, RootDir: ".", PackageManager: "npm",
		NodeVersion: "22", SPAFallback: true, Status: "active",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := st.CreateProject(ctx, project2); err != nil {
		t.Fatal(err)
	}
	repoUpdated := *repo
	repoUpdated.ID = domain.NewID()
	repoUpdated.ProjectID = project2.ID
	repoUpdated.ProductionBranch = "release"
	if err := st.UpsertRepository(ctx, &repoUpdated); err != nil {
		t.Fatal(err)
	}
	gotRepo, err := st.GetRepository(ctx, repo.ID)
	if err != nil || gotRepo.ProjectID != project2.ID || gotRepo.ProductionBranch != "release" {
		t.Fatalf("repo upsert got=%+v err=%v", gotRepo, err)
	}

	// Migration down (reverse order) on the disposable DB, then up again
	// to leave a clean schema. Proves goose Down sections are valid SQL.
	for i := len(files) - 1; i >= 0; i-- {
		raw, _ := os.ReadFile(files[i])
		parts := strings.Split(string(raw), "-- +goose Down")
		if len(parts) < 2 {
			t.Fatalf("migration %s has no Down section", files[i])
		}
		down := strings.ReplaceAll(parts[1], "-- +goose StatementBegin", "")
		down = strings.ReplaceAll(down, "-- +goose StatementEnd", "")
		if _, err := pool.Exec(ctx, down); err != nil {
			t.Fatalf("migration down %s: %v", filepath.Base(files[i]), err)
		}
	}
	var tables int
	pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename='projects'`).Scan(&tables)
	if tables != 0 {
		t.Fatal("projects table survived migration down")
	}
}
