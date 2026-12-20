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
