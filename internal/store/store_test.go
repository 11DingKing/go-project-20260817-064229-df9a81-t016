package store

import (
	"context"
	"testing"
	"time"

	"supplyfund/internal/domain"
)

func TestCreateAndGetApplication(t *testing.T) {
	s := New("")
	ctx := context.Background()
	app := &domain.Application{
		ID:           "APP-1",
		EnterpriseID: "ENT-1",
		ProjectName:  "Battery Upgrade",
		Status:       domain.StatusSubmitted,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := s.Mutate(ctx, func(m Mutator) error {
		return m.PutApplication(app)
	}); err != nil {
		t.Fatalf("PutApplication: %v", err)
	}
	got, err := s.GetApplication(ctx, "APP-1")
	if err != nil {
		t.Fatalf("GetApplication: %v", err)
	}
	if got.EnterpriseID != "ENT-1" {
		t.Errorf("expected ENT-1, got %s", got.EnterpriseID)
	}
	// Verify mutation isolation: modifying the returned copy does not affect the store
	got.ProjectName = "tampered"
	got2, _ := s.GetApplication(ctx, "APP-1")
	if got2.ProjectName != "Battery Upgrade" {
		t.Error("store was mutated through returned copy")
	}
}

func TestDuplicateApplicationDetection(t *testing.T) {
	s := New("")
	ctx := context.Background()
	app := &domain.Application{
		ID:           "APP-1",
		EnterpriseID: "ENT-1",
		ProjectName:  "Battery Upgrade",
		Status:       domain.StatusSubmitted,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	_ = s.Mutate(ctx, func(m Mutator) error { return m.PutApplication(app) })

	// Active application should be found
	err := s.Mutate(ctx, func(m Mutator) error {
		_, err := m.GetApplicationByEnterpriseAndProject("ENT-1", "Battery Upgrade")
		return err
	})
	if err != nil {
		t.Errorf("expected to find duplicate, got %v", err)
	}

	// Withdrawn application should not block
	app.Status = domain.StatusWithdrawn
	_ = s.Mutate(ctx, func(m Mutator) error { return m.PutApplication(app) })
	err = s.Mutate(ctx, func(m Mutator) error {
		_, err := m.GetApplicationByEnterpriseAndProject("ENT-1", "Battery Upgrade")
		return err
	})
	if err != domain.ErrNotFound {
		t.Errorf("expected ErrNotFound for withdrawn app, got %v", err)
	}
}

func TestFundPoolMutation(t *testing.T) {
	s := New("")
	ctx := context.Background()
	err := s.Mutate(ctx, func(m Mutator) error {
		return m.PutFundPool(&domain.FundPool{
			TotalAmount:         1000000,
			SingleEnterpriseCap: 500000,
		})
	})
	if err != nil {
		t.Fatalf("PutFundPool: %v", err)
	}
	pool, err := s.GetFundPool(ctx)
	if err != nil {
		t.Fatalf("GetFundPool: %v", err)
	}
	if pool.TotalAmount != 1000000 {
		t.Errorf("expected 1000000, got %d", pool.TotalAmount)
	}
	if pool.Available() != 1000000 {
		t.Errorf("expected available 1000000, got %d", pool.Available())
	}
}

func TestStoreFilePersistence(t *testing.T) {
	tmpFile := t.TempDir() + "/data.json"
	s1 := New(tmpFile)
	ctx := context.Background()
	_ = s1.Mutate(ctx, func(m Mutator) error {
		return m.PutApplication(&domain.Application{
			ID:           "APP-1",
			EnterpriseID: "ENT-1",
			ProjectName:  "Persisted Project",
			Status:       domain.StatusSubmitted,
			CreatedAt:    time.Now(),
			UpdatedAt:    time.Now(),
		})
	})
	// New store instance loading from the same file
	s2 := New(tmpFile)
	got, err := s2.GetApplication(ctx, "APP-1")
	if err != nil {
		t.Fatalf("expected to load from file: %v", err)
	}
	if got.ProjectName != "Persisted Project" {
		t.Errorf("expected Persisted Project, got %s", got.ProjectName)
	}
}

func TestReviewStorageAndDedup(t *testing.T) {
	s := New("")
	ctx := context.Background()
	now := time.Now()
	_ = s.Mutate(ctx, func(m Mutator) error {
		return m.PutReview(&domain.Review{
			ID: "REV-1", ApplicationID: "APP-1", ExpertID: "EXP-1",
			Score: 85, CreatedAt: now,
		})
	})
	// Same expert submitting again should update, not duplicate
	_ = s.Mutate(ctx, func(m Mutator) error {
		return m.PutReview(&domain.Review{
			ID: "REV-2", ApplicationID: "APP-1", ExpertID: "EXP-1",
			Score: 90, CreatedAt: now,
		})
	})
	reviews, err := s.ListReviewsByApplication(ctx, "APP-1")
	if err != nil {
		t.Fatalf("ListReviews: %v", err)
	}
	if len(reviews) != 1 {
		t.Fatalf("expected 1 review (dedup by expert), got %d", len(reviews))
	}
	if reviews[0].Score != 90 {
		t.Errorf("expected updated score 90, got %d", reviews[0].Score)
	}
}

func TestNextIDUniqueness(t *testing.T) {
	s := New("")
	ctx := context.Background()
	ids := make(map[string]bool)
	_ = s.Mutate(ctx, func(m Mutator) error {
		for i := 0; i < 100; i++ {
			id := m.NextID("APP")
			if ids[id] {
				return errDuplicateID
			}
			ids[id] = true
		}
		return nil
	})
	if len(ids) != 100 {
		t.Errorf("expected 100 unique IDs, got %d", len(ids))
	}
}

var errDuplicateID = errTest("duplicate id")

type errTest string

func (e errTest) Error() string { return string(e) }
