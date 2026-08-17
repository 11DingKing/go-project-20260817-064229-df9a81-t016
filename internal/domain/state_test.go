package domain

import (
	"testing"
	"time"
)

func TestValidTransitions(t *testing.T) {
	cases := []struct {
		name string
		from ApplicationStatus
		to   ApplicationStatus
		want bool
	}{
		{"submitted to under_review", StatusSubmitted, StatusUnderReview, true},
		{"submitted to withdrawn", StatusSubmitted, StatusWithdrawn, true},
		{"under_review to approved", StatusUnderReview, StatusApproved, true},
		{"under_review to rejected", StatusUnderReview, StatusRejected, true},
		{"approved to allocating", StatusApproved, StatusAllocating, true},
		{"allocating to allocated", StatusAllocating, StatusAllocated, true},
		{"allocating to alloc_failed", StatusAllocating, StatusAllocFailed, true},
		{"alloc_failed to allocating", StatusAllocFailed, StatusAllocating, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanTransition(tc.from, tc.to); got != tc.want {
				t.Errorf("CanTransition(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestInvalidTransitions(t *testing.T) {
	cases := []struct {
		name string
		from ApplicationStatus
		to   ApplicationStatus
	}{
		{"submitted to approved", StatusSubmitted, StatusApproved},
		{"submitted to allocated", StatusSubmitted, StatusAllocated},
		{"allocated to submitted", StatusAllocated, StatusSubmitted},
		{"rejected to submitted", StatusRejected, StatusSubmitted},
		{"withdrawn to submitted", StatusWithdrawn, StatusSubmitted},
		{"under_review to allocated", StatusUnderReview, StatusAllocated},
		{"approved to rejected", StatusApproved, StatusRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if CanTransition(tc.from, tc.to) {
				t.Errorf("CanTransition(%s, %s) should be false", tc.from, tc.to)
			}
			if err := ValidateTransition(tc.from, tc.to); err == nil {
				t.Errorf("ValidateTransition(%s, %s) should return error", tc.from, tc.to)
			}
		})
	}
}

func TestIsActiveStatus(t *testing.T) {
	active := []ApplicationStatus{StatusSubmitted, StatusUnderReview, StatusApproved, StatusAllocating, StatusAllocated, StatusAllocFailed}
	for _, s := range active {
		if !s.IsActive() {
			t.Errorf("status %s should be active (blocks duplicates)", s)
		}
	}
	inactive := []ApplicationStatus{StatusWithdrawn, StatusRejected}
	for _, s := range inactive {
		if s.IsActive() {
			t.Errorf("status %s should not be active", s)
		}
	}
}

func TestValidateMaterials(t *testing.T) {
	t.Run("complete materials pass", func(t *testing.T) {
		mats := []Material{
			{Type: "project_plan", Content: "plan data"},
			{Type: "capacity_proof", Content: "proof data"},
			{Type: "employment_commitment", Content: "commitment data"},
			{Type: "financial_statement", Content: "statement data"},
		}
		if err := ValidateMaterials(mats); err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
	})
	t.Run("missing material fails", func(t *testing.T) {
		mats := []Material{
			{Type: "project_plan", Content: "plan"},
			{Type: "capacity_proof", Content: "proof"},
		}
		if err := ValidateMaterials(mats); err != ErrMaterialsIncomplete {
			t.Fatalf("expected ErrMaterialsIncomplete, got %v", err)
		}
	})
	t.Run("empty content fails", func(t *testing.T) {
		mats := []Material{
			{Type: "project_plan", Content: ""},
			{Type: "capacity_proof", Content: "proof"},
			{Type: "employment_commitment", Content: "commit"},
			{Type: "financial_statement", Content: "statement"},
		}
		if err := ValidateMaterials(mats); err != ErrMaterialsIncomplete {
			t.Fatalf("expected ErrMaterialsIncomplete, got %v", err)
		}
	})
}

func TestFundPoolAvailable(t *testing.T) {
	p := &FundPool{TotalAmount: 1000, AllocatedAmount: 300, ReservedAmount: 200}
	if p.Available() != 500 {
		t.Errorf("expected 500, got %d", p.Available())
	}
}

func TestWindowIsOpen(t *testing.T) {
	now := time.Now()
	w := &ApplicationWindow{OpenAt: now.Add(-time.Hour), CloseAt: now.Add(time.Hour), Active: true}
	if !w.IsOpen(now) {
		t.Error("window should be open")
	}
	w.Active = false
	if w.IsOpen(now) {
		t.Error("inactive window should not be open")
	}
	w.Active = true
	past := &ApplicationWindow{OpenAt: now.Add(-2 * time.Hour), CloseAt: now.Add(-time.Hour), Active: true}
	if past.IsOpen(now) {
		t.Error("past window should not be open")
	}
}

func TestAccountIsValid(t *testing.T) {
	valid := AccountInfo{BankName: "ICBC", AccountNo: "123", AccountName: "Co"}
	if !valid.IsValid() {
		t.Error("expected valid account")
	}
	invalid := AccountInfo{BankName: "", AccountNo: "123", AccountName: "Co"}
	if invalid.IsValid() {
		t.Error("expected invalid account")
	}
}

func TestIsCommittedStatus(t *testing.T) {
	committed := []ApplicationStatus{StatusApproved, StatusAllocating, StatusAllocated}
	for _, s := range committed {
		if !s.IsCommitted() {
			t.Errorf("status %s should be committed", s)
		}
	}
	notCommitted := []ApplicationStatus{StatusSubmitted, StatusUnderReview, StatusAllocFailed, StatusRejected, StatusWithdrawn}
	for _, s := range notCommitted {
		if s.IsCommitted() {
			t.Errorf("status %s should not be committed", s)
		}
	}
}
