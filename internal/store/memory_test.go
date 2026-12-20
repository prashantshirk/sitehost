package store

import (
	"context"
	"testing"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
)

// FIFO + global concurrency 1 at the store layer.
func TestMemoryFIFOConcurrencyOne(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	ids := []string{}
	for i := 0; i < 3; i++ {
		d := &domain.Deployment{ID: domain.NewID(), ProjectID: "p1", Source: "zip", Status: "queued",
			QueuedAt: time.Now().UTC(), CreatedAt: time.Now().UTC()}
		ids = append(ids, d.ID)
		if err := m.CreateDeployment(ctx, d); err != nil {
			t.Fatal(err)
		}
		job := &domain.Job{ID: domain.NewID(), DeploymentID: d.ID, State: "queued",
			CreatedAt: time.Now().UTC().Add(time.Duration(i) * time.Second)}
		if err := m.EnqueueJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	first, err := m.ClaimNextJob(ctx, "w1")
	if err != nil || first.DeploymentID != ids[0] {
		t.Fatalf("first claim=%v err=%v", first, err)
	}
	if _, err := m.ClaimNextJob(ctx, "w2"); err == nil {
		t.Fatal("second concurrent claim succeeded")
	}
	m.FinishJob(ctx, first.ID, "done")
	second, err := m.ClaimNextJob(ctx, "w1")
	if err != nil || second.DeploymentID != ids[1] {
		t.Fatalf("second claim=%v err=%v", second, err)
	}
}

func TestUpsertRepositoryUpdatesBranchAndProject(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	repo := &domain.GithubRepository{
		ID: domain.NewID(), InstallationID: "i1", GithubInstallationID: 10,
		OwnerID: "u1", GithubRepoID: 999, FullName: "u1/site",
		DefaultBranch: "main", ProductionBranch: "main", ProjectID: "p1",
		CreatedAt: time.Now().UTC(),
	}
	if err := m.UpsertRepository(ctx, repo); err != nil {
		t.Fatal(err)
	}
	// Linking to a new project and changing production branch must persist.
	updated := *repo
	updated.ID = domain.NewID()
	updated.ProjectID = "p2"
	updated.ProductionBranch = "release"
	if err := m.UpsertRepository(ctx, &updated); err != nil {
		t.Fatal(err)
	}
	got, err := m.GetRepository(ctx, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != "p2" || got.ProductionBranch != "release" {
		t.Fatalf("expected p2/release, got %q/%q", got.ProjectID, got.ProductionBranch)
	}
}
