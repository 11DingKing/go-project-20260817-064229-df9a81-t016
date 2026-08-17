package domain

import (
	"errors"
	"time"
)

// Common domain errors returned by business logic.
var (
	ErrNotFound             = errors.New("entity not found")
	ErrInvalidTransition    = errors.New("invalid status transition")
	ErrWindowClosed         = errors.New("application window is closed")
	ErrMaterialsIncomplete  = errors.New("application materials are incomplete")
	ErrDuplicateApplication = errors.New("duplicate application for same enterprise and project")
	ErrInsufficientFunds    = errors.New("insufficient funds in pool")
	ErrCapExceeded          = errors.New("single enterprise cap would be exceeded")
	ErrVersionConflict      = errors.New("optimistic version conflict")
	ErrInvalidInput         = errors.New("invalid input")
	ErrAccountInvalid       = errors.New("enterprise account is invalid")
)

// ApplicationStatus represents the lifecycle state of a funding application.
type ApplicationStatus string

const (
	StatusSubmitted   ApplicationStatus = "submitted"
	StatusUnderReview ApplicationStatus = "under_review"
	StatusApproved    ApplicationStatus = "approved"
	StatusRejected    ApplicationStatus = "rejected"
	StatusAllocating  ApplicationStatus = "allocating"
	StatusAllocated   ApplicationStatus = "allocated"
	StatusAllocFailed ApplicationStatus = "alloc_failed"
	StatusWithdrawn   ApplicationStatus = "withdrawn"
)

// IsActive returns true when the status blocks new submissions for the same enterprise+project.
func (s ApplicationStatus) IsActive() bool {
	switch s {
	case StatusWithdrawn, StatusRejected:
		return false
	default:
		return true
	}
}

// IsCommitted returns true when the application has an approved amount counting toward the enterprise cap.
func (s ApplicationStatus) IsCommitted() bool {
	switch s {
	case StatusApproved, StatusAllocating, StatusAllocated:
		return true
	default:
		return false
	}
}

// Application is a transformation project funding request submitted by an enterprise.
type Application struct {
	ID               string            `json:"id"`
	EnterpriseID     string            `json:"enterprise_id"`
	ProjectName      string            `json:"project_name"`
	ProjectType      string            `json:"project_type"`
	Description      string            `json:"description"`
	RequestedAmount  int64             `json:"requested_amount"`
	CapacityCommit   int               `json:"capacity_commit"`
	EmploymentCommit int               `json:"employment_commit"`
	Materials        []Material        `json:"materials"`
	Status           ApplicationStatus `json:"status"`
	Version          int64             `json:"version"`
	SubmittedAt      *time.Time        `json:"submitted_at,omitempty"`
	ApprovedAmount   int64             `json:"approved_amount,omitempty"`
	RejectReason     string            `json:"reject_reason,omitempty"`
	Account          AccountInfo       `json:"account"`
	ReviewCount      int               `json:"review_count"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// Material is a supporting document attached to an application.
type Material struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

// AccountInfo is the enterprise bank account used for fund disbursement.
type AccountInfo struct {
	BankName    string `json:"bank_name"`
	AccountNo   string `json:"account_no"`
	AccountName string `json:"account_name"`
}

// IsValid checks that all account fields are non-empty.
func (a AccountInfo) IsValid() bool {
	return a.BankName != "" && a.AccountNo != "" && a.AccountName != ""
}

// Review is an expert evaluation of an application.
type Review struct {
	ID             string    `json:"id"`
	ApplicationID  string    `json:"application_id"`
	ExpertID       string    `json:"expert_id"`
	Score          int       `json:"score"`
	Opinion        string    `json:"opinion"`
	Recommendation string    `json:"recommendation"`
	CreatedAt      time.Time `json:"created_at"`
}

// FundPool tracks the total allocation pool, reservations, and per-enterprise cap.
type FundPool struct {
	TotalAmount         int64 `json:"total_amount"`
	AllocatedAmount     int64 `json:"allocated_amount"`
	ReservedAmount      int64 `json:"reserved_amount"`
	SingleEnterpriseCap int64 `json:"single_enterprise_cap"`
	Version             int64 `json:"version"`
}

// Available returns the amount still uncommitted (neither allocated nor reserved).
func (p *FundPool) Available() int64 {
	return p.TotalAmount - p.AllocatedAmount - p.ReservedAmount
}

// ApplicationWindow defines a fixed submission window.
type ApplicationWindow struct {
	ID      string    `json:"id"`
	OpenAt  time.Time `json:"open_at"`
	CloseAt time.Time `json:"close_at"`
	Active  bool      `json:"active"`
}

// IsOpen returns true if the window is active and the given time falls within [OpenAt, CloseAt).
func (w *ApplicationWindow) IsOpen(now time.Time) bool {
	return w.Active && (now.Equal(w.OpenAt) || now.After(w.OpenAt)) && now.Before(w.CloseAt)
}

// AllocationStatus represents the state of a fund disbursement attempt.
type AllocationStatus string

const (
	AllocationPending AllocationStatus = "pending"
	AllocationSuccess AllocationStatus = "success"
	AllocationFailed  AllocationStatus = "failed"
)

// Allocation is a fund disbursement record.
type Allocation struct {
	ID            string           `json:"id"`
	ApplicationID string           `json:"application_id"`
	EnterpriseID  string           `json:"enterprise_id"`
	Amount        int64            `json:"amount"`
	Status        AllocationStatus `json:"status"`
	Attempt       int              `json:"attempt"`
	Error         string           `json:"error,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	ExecutedAt    *time.Time       `json:"executed_at,omitempty"`
}

// OperationLog is an immutable audit trail entry for supervision.
type OperationLog struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	ActorID    string    `json:"actor_id"`
	ActorRole  string    `json:"actor_role"`
	Action     string    `json:"action"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Details    string    `json:"details,omitempty"`
}

// RequiredMaterialTypes are the mandatory document types for a valid submission.
var RequiredMaterialTypes = []string{
	"project_plan",
	"capacity_proof",
	"employment_commitment",
	"financial_statement",
}

// ValidateMaterials checks that every required material type is present with non-empty content.
func ValidateMaterials(materials []Material) error {
	has := make(map[string]bool)
	for _, m := range materials {
		if m.Type != "" && m.Content != "" {
			has[m.Type] = true
		}
	}
	for _, req := range RequiredMaterialTypes {
		if !has[req] {
			return ErrMaterialsIncomplete
		}
	}
	return nil
}
