package service

import (
	"context"
	"fmt"

	"supplyfund/internal/domain"
	"supplyfund/internal/store"
)

// ApproveRequest is the input for authority approval.
type ApproveRequest struct {
	ApplicationID  string
	ApprovedAmount int64
	ActorID        string
}

// ApproveApplication transitions an application to approved status after
// real-time validation of the pool total and the single-enterprise cap.
// The approved amount is reserved against the pool to prevent over-commitment.
func (s *Service) ApproveApplication(ctx context.Context, req ApproveRequest) error {
	if req.ApplicationID == "" {
		return fmt.Errorf("%w: application_id is required", domain.ErrInvalidInput)
	}
	if req.ApprovedAmount <= 0 {
		return fmt.Errorf("%w: approved_amount must be positive", domain.ErrInvalidInput)
	}

	return s.store.Mutate(ctx, func(m store.Mutator) error {
		app, err := m.GetApplication(req.ApplicationID)
		if err != nil {
			return err
		}
		if err := domain.ValidateTransition(app.Status, domain.StatusApproved); err != nil {
			return err
		}
		if req.ApprovedAmount > app.RequestedAmount {
			return fmt.Errorf("%w: approved amount %d exceeds requested %d",
				domain.ErrInvalidInput, req.ApprovedAmount, app.RequestedAmount)
		}

		pool, err := m.GetFundPool()
		if err != nil {
			return err
		}
		if pool.Available() < req.ApprovedAmount {
			return fmt.Errorf("%w: available=%d needed=%d",
				domain.ErrInsufficientFunds, pool.Available(), req.ApprovedAmount)
		}

		// Single-enterprise cap: sum of committed amounts for this enterprise plus the new approval.
		committed := int64(0)
		for _, a := range m.ListApplications() {
			if a.EnterpriseID == app.EnterpriseID && a.ID != app.ID && a.Status.IsCommitted() {
				committed += a.ApprovedAmount
			}
		}
		if committed+req.ApprovedAmount > pool.SingleEnterpriseCap {
			return fmt.Errorf("%w: existing=%d new=%d cap=%d",
				domain.ErrCapExceeded, committed, req.ApprovedAmount, pool.SingleEnterpriseCap)
		}

		now := s.now()
		app.Status = domain.StatusApproved
		app.ApprovedAmount = req.ApprovedAmount
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}

		pool.ReservedAmount += req.ApprovedAmount
		pool.Version++
		if err := m.PutFundPool(pool); err != nil {
			return err
		}

		m.AppendLog(s.newLog(m, req.ActorID, "authority", "approve_application",
			"application", app.ID, fmt.Sprintf("amount=%d reserved=%d", req.ApprovedAmount, pool.ReservedAmount)))
		return nil
	})
}

// RejectApplication transitions an application to rejected status.
func (s *Service) RejectApplication(ctx context.Context, appID, reason, actorID string) error {
	if appID == "" {
		return fmt.Errorf("%w: application_id is required", domain.ErrInvalidInput)
	}
	return s.store.Mutate(ctx, func(m store.Mutator) error {
		app, err := m.GetApplication(appID)
		if err != nil {
			return err
		}
		if err := domain.ValidateTransition(app.Status, domain.StatusRejected); err != nil {
			return err
		}
		now := s.now()
		app.Status = domain.StatusRejected
		app.RejectReason = reason
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, actorID, "authority", "reject_application",
			"application", appID, reason))
		return nil
	})
}
