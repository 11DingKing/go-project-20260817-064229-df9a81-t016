package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"supplyfund/internal/domain"
	"supplyfund/internal/store"
)

func setupTestService(t *testing.T) *Service {
	t.Helper()
	st := store.New("")
	svc := New(st, Config{
		FundPoolTotal:       10_000_000,
		FundPoolCap:         4_000_000,
		WindowDurationHours: 720,
	})
	now := time.Now()
	_, err := svc.CreateWindow(context.Background(), now.Add(-time.Hour), now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}
	return svc
}

func validSubmitRequest(entID, project string) SubmitRequest {
	return SubmitRequest{
		EnterpriseID:     entID,
		ProjectName:      project,
		ProjectType:      "battery",
		Description:      "Battery cell upgrade project",
		RequestedAmount:  1_000_000,
		CapacityCommit:   1000,
		EmploymentCommit: 50,
		Materials: []domain.Material{
			{Type: "project_plan", Content: "plan"},
			{Type: "capacity_proof", Content: "proof"},
			{Type: "employment_commitment", Content: "commit"},
			{Type: "financial_statement", Content: "statement"},
		},
		Account: domain.AccountInfo{
			BankName:    "ICBC",
			AccountNo:   "6222000112345678",
			AccountName: "Test Enterprise",
		},
	}
}

func fullApprove(t *testing.T, svc *Service, appID string, amount int64) {
	t.Helper()
	_, _ = svc.SubmitReview(context.Background(), ReviewRequest{
		ApplicationID: appID, ExpertID: "EXP-auto", Score: 85,
		Opinion: "auto", Recommendation: "approve",
	})
	if err := svc.ApproveApplication(context.Background(), ApproveRequest{
		ApplicationID:  appID,
		ApprovedAmount: amount,
		ActorID:        "auth-1",
	}); err != nil {
		t.Fatalf("ApproveApplication: %v", err)
	}
}

func TestSubmitApplicationHappyPath(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	app, err := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project Alpha"))
	if err != nil {
		t.Fatalf("SubmitApplication: %v", err)
	}
	if app.Status != domain.StatusSubmitted {
		t.Errorf("expected submitted, got %s", app.Status)
	}
	if app.ID == "" {
		t.Error("expected non-empty ID")
	}
	if app.SubmittedAt == nil {
		t.Error("expected non-nil SubmittedAt")
	}
}

func TestSubmitOutsideWindow(t *testing.T) {
	st := store.New("")
	svc := New(st, Config{FundPoolTotal: 10_000_000, FundPoolCap: 4_000_000})
	ctx := context.Background()
	// No window created → should fail
	_, err := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project"))
	if !errors.Is(err, domain.ErrWindowClosed) {
		t.Fatalf("expected ErrWindowClosed, got %v", err)
	}
}

func TestSubmitIncompleteMaterials(t *testing.T) {
	svc := setupTestService(t)
	req := validSubmitRequest("ENT-1", "Project Beta")
	req.Materials = req.Materials[:2] // remove required materials
	_, err := svc.SubmitApplication(context.Background(), req)
	if !errors.Is(err, domain.ErrMaterialsIncomplete) {
		t.Fatalf("expected ErrMaterialsIncomplete, got %v", err)
	}
}

func TestDuplicateSubmission(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	req := validSubmitRequest("ENT-1", "Project Gamma")
	if _, err := svc.SubmitApplication(ctx, req); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	_, err := svc.SubmitApplication(ctx, req)
	if !errors.Is(err, domain.ErrDuplicateApplication) {
		t.Fatalf("expected ErrDuplicateApplication, got %v", err)
	}
}

func TestExpertReviewParallel(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	app, _ := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project Delta"))

	var wg sync.WaitGroup
	var success int32
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := svc.SubmitReview(ctx, ReviewRequest{
				ApplicationID:  app.ID,
				ExpertID:       fmt.Sprintf("EXP-%d", idx),
				Score:          70 + idx,
				Opinion:        "review",
				Recommendation: "approve",
			})
			if err == nil {
				atomic.AddInt32(&success, 1)
			}
		}(i)
	}
	wg.Wait()

	if int(success) != 5 {
		t.Errorf("expected 5 successful reviews, got %d", success)
	}
	reviews, _ := svc.ListReviews(ctx, app.ID)
	if len(reviews) != 5 {
		t.Errorf("expected 5 reviews stored, got %d", len(reviews))
	}
	got, _ := svc.GetApplication(ctx, app.ID)
	if got.Status != domain.StatusUnderReview {
		t.Errorf("expected under_review, got %s", got.Status)
	}
	if got.ReviewCount != 5 {
		t.Errorf("expected review_count=5, got %d", got.ReviewCount)
	}
}

func TestApproveApplicationSuccess(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	app, _ := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project Epsilon"))
	_, _ = svc.SubmitReview(ctx, ReviewRequest{
		ApplicationID: app.ID, ExpertID: "EXP-1", Score: 90, Recommendation: "approve",
	})
	if err := svc.ApproveApplication(ctx, ApproveRequest{
		ApplicationID: app.ID, ApprovedAmount: 800_000, ActorID: "auth-1",
	}); err != nil {
		t.Fatalf("ApproveApplication: %v", err)
	}
	got, _ := svc.GetApplication(ctx, app.ID)
	if got.Status != domain.StatusApproved {
		t.Errorf("expected approved, got %s", got.Status)
	}
	if got.ApprovedAmount != 800_000 {
		t.Errorf("expected 800000, got %d", got.ApprovedAmount)
	}
	pool, _ := svc.GetFundPool(ctx)
	if pool.ReservedAmount != 800_000 {
		t.Errorf("expected reserved 800000, got %d", pool.ReservedAmount)
	}
}

func TestApproveInsufficientFunds(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	req := validSubmitRequest("ENT-1", "Project Zeta")
	req.RequestedAmount = 100_000_000 // exceeds pool total of 10M
	app, _ := svc.SubmitApplication(ctx, req)
	_, _ = svc.SubmitReview(ctx, ReviewRequest{
		ApplicationID: app.ID, ExpertID: "EXP-1", Score: 80, Recommendation: "approve",
	})
	err := svc.ApproveApplication(ctx, ApproveRequest{
		ApplicationID: app.ID, ApprovedAmount: 100_000_000, ActorID: "auth-1",
	})
	if !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("expected ErrInsufficientFunds, got %v", err)
	}
}

func TestApproveCapExceeded(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	// First application approved at 3.5M (cap is 4M)
	req1 := validSubmitRequest("ENT-1", "Project A")
	req1.RequestedAmount = 4_000_000
	app1, _ := svc.SubmitApplication(ctx, req1)
	fullApprove(t, svc, app1.ID, 3_500_000)
	// Second application from same enterprise: 3.5M + 1M = 4.5M > 4M cap
	req2 := validSubmitRequest("ENT-1", "Project B")
	req2.RequestedAmount = 2_000_000
	app2, _ := svc.SubmitApplication(ctx, req2)
	_, _ = svc.SubmitReview(ctx, ReviewRequest{
		ApplicationID: app2.ID, ExpertID: "EXP-cap", Score: 80, Recommendation: "approve",
	})
	err := svc.ApproveApplication(ctx, ApproveRequest{
		ApplicationID: app2.ID, ApprovedAmount: 1_000_000, ActorID: "auth-1",
	})
	if !errors.Is(err, domain.ErrCapExceeded) {
		t.Fatalf("expected ErrCapExceeded, got %v", err)
	}
}

func TestAllocationSuccess(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	app, _ := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project Alloc"))
	fullApprove(t, svc, app.ID, 1_000_000)

	alloc, err := svc.ExecuteAllocation(ctx, app.ID, "fiscal-1")
	if err != nil {
		t.Fatalf("ExecuteAllocation: %v", err)
	}
	if alloc.Status != domain.AllocationSuccess {
		t.Errorf("expected success, got %s", alloc.Status)
	}
	got, _ := svc.GetApplication(ctx, app.ID)
	if got.Status != domain.StatusAllocated {
		t.Errorf("expected allocated, got %s", got.Status)
	}
	pool, _ := svc.GetFundPool(ctx)
	if pool.AllocatedAmount != 1_000_000 {
		t.Errorf("expected allocated 1000000, got %d", pool.AllocatedAmount)
	}
	if pool.ReservedAmount != 0 {
		t.Errorf("expected reserved 0, got %d", pool.ReservedAmount)
	}
}

func TestAllocationFailureAndRetry(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	req := validSubmitRequest("ENT-1", "Project Fail")
	req.Account = domain.AccountInfo{} // invalid account
	app, err := svc.SubmitApplication(ctx, req)
	if err != nil {
		t.Fatalf("SubmitApplication: %v", err)
	}
	// Approve at amount (reservation made)
	fullApprove(t, svc, app.ID, 1_000_000)
	pool, _ := svc.GetFundPool(ctx)
	if pool.ReservedAmount != 1_000_000 {
		t.Fatalf("expected reserved 1000000, got %d", pool.ReservedAmount)
	}

	// Allocation should fail
	alloc, err := svc.ExecuteAllocation(ctx, app.ID, "fiscal-1")
	if err != nil {
		t.Fatalf("ExecuteAllocation: %v", err)
	}
	if alloc.Status != domain.AllocationFailed {
		t.Fatalf("expected failed, got %s", alloc.Status)
	}
	got, _ := svc.GetApplication(ctx, app.ID)
	if got.Status != domain.StatusAllocFailed {
		t.Errorf("expected alloc_failed, got %s", got.Status)
	}
	// Reservation should be released
	pool, _ = svc.GetFundPool(ctx)
	if pool.ReservedAmount != 0 {
		t.Errorf("expected reserved 0 after rollback, got %d", pool.ReservedAmount)
	}
	if pool.AllocatedAmount != 0 {
		t.Errorf("expected allocated 0, got %d", pool.AllocatedAmount)
	}

	// Fix account and retry
	if err := svc.UpdateAccount(ctx, app.ID, domain.AccountInfo{
		BankName: "CCB", AccountNo: "6228480012345678", AccountName: "Fixed Enterprise",
	}, "ENT-1"); err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}
	if err := svc.RetryAllocation(ctx, alloc.ID, "fiscal-1"); err != nil {
		t.Fatalf("RetryAllocation: %v", err)
	}
	got, _ = svc.GetApplication(ctx, app.ID)
	if got.Status != domain.StatusAllocated {
		t.Errorf("expected allocated after retry, got %s", got.Status)
	}
	pool, _ = svc.GetFundPool(ctx)
	if pool.AllocatedAmount != 1_000_000 {
		t.Errorf("expected allocated 1000000 after retry, got %d", pool.AllocatedAmount)
	}
	pending, _ := svc.ListPendingAllocations(ctx)
	if len(pending) != 0 {
		t.Errorf("expected 0 pending, got %d", len(pending))
	}
}

func TestConcurrentApprovalsPoolGuard(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	// Pool total = 10M, cap = 4M
	// 3 applications from different enterprises, each requesting 4M
	// Only 2 approvals should succeed (2*4M=8M < 10M, 3*4M=12M > 10M)
	var apps []string
	for i := 0; i < 3; i++ {
		req := validSubmitRequest(fmt.Sprintf("ENT-%d", i), fmt.Sprintf("Project %d", i))
		req.RequestedAmount = 4_000_000
		app, _ := svc.SubmitApplication(ctx, req)
		apps = append(apps, app.ID)
		// Submit a review to move each app to under_review
		_, _ = svc.SubmitReview(ctx, ReviewRequest{
			ApplicationID: app.ID, ExpertID: "EXP-shared",
			Score: 80, Recommendation: "approve",
		})
	}

	var wg sync.WaitGroup
	var success int32
	for _, id := range apps {
		wg.Add(1)
		go func(appID string) {
			defer wg.Done()
			err := svc.ApproveApplication(ctx, ApproveRequest{
				ApplicationID: appID, ApprovedAmount: 4_000_000, ActorID: "auth",
			})
			if err == nil {
				atomic.AddInt32(&success, 1)
			}
		}(id)
	}
	wg.Wait()

	if int(success) != 2 {
		t.Errorf("expected exactly 2 successful approvals, got %d", success)
	}
	pool, _ := svc.GetFundPool(ctx)
	if pool.ReservedAmount != 8_000_000 {
		t.Errorf("expected reserved 8000000, got %d", pool.ReservedAmount)
	}
	if pool.Available() != 2_000_000 {
		t.Errorf("expected available 2000000, got %d", pool.Available())
	}
}

func TestConcurrentDuplicateSubmission(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var success int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.SubmitApplication(ctx, validSubmitRequest("ENT-SAME", "Same Project"))
			if err == nil {
				atomic.AddInt32(&success, 1)
			}
		}()
	}
	wg.Wait()
	if int(success) != 1 {
		t.Errorf("expected exactly 1 successful submission, got %d", success)
	}
}

func TestWithdrawApplication(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()
	app, _ := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project Withdraw"))
	if err := svc.WithdrawApplication(ctx, app.ID, "ENT-1"); err != nil {
		t.Fatalf("WithdrawApplication: %v", err)
	}
	got, _ := svc.GetApplication(ctx, app.ID)
	if got.Status != domain.StatusWithdrawn {
		t.Errorf("expected withdrawn, got %s", got.Status)
	}
	// After withdrawal, same enterprise+project should be submittable again
	_, err := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Project Withdraw"))
	if err != nil {
		t.Errorf("expected resubmit after withdrawal to succeed, got %v", err)
	}
}

func TestFullLifecycle(t *testing.T) {
	svc := setupTestService(t)
	ctx := context.Background()

	// Submit
	app, err := svc.SubmitApplication(ctx, validSubmitRequest("ENT-1", "Lifecycle Project"))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	// Review
	_, err = svc.SubmitReview(ctx, ReviewRequest{
		ApplicationID: app.ID, ExpertID: "EXP-1", Score: 88,
		Opinion: "solid", Recommendation: "approve",
	})
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	// Approve
	err = svc.ApproveApplication(ctx, ApproveRequest{
		ApplicationID: app.ID, ApprovedAmount: 500_000, ActorID: "auth",
	})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	// Allocate
	alloc, err := svc.ExecuteAllocation(ctx, app.ID, "fiscal")
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if alloc.Status != domain.AllocationSuccess {
		t.Fatalf("expected success, got %s", alloc.Status)
	}
	// Verify audit trail
	logs, _ := svc.ListLogs(ctx, 100)
	if len(logs) < 4 {
		t.Errorf("expected at least 4 log entries, got %d", len(logs))
	}
	// Verify pool
	pool, _ := svc.GetFundPool(ctx)
	if pool.AllocatedAmount != 500_000 {
		t.Errorf("expected allocated 500000, got %d", pool.AllocatedAmount)
	}
}
