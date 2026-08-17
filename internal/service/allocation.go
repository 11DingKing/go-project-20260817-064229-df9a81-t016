package service

import (
	"context"
	"fmt"

	"supplyfund/internal/domain"
	"supplyfund/internal/store"
)

// ExecuteAllocation disburses funds for an approved application.
// If the account is invalid the allocation fails, the reservation is released,
// a retry task is created, and the application transitions to alloc_failed.
func (s *Service) ExecuteAllocation(ctx context.Context, appID, actorID string) (*domain.Allocation, error) {
	var result *domain.Allocation
	err := s.store.Mutate(ctx, func(m store.Mutator) error {
		app, err := m.GetApplication(appID)
		if err != nil {
			return err
		}
		if err := domain.ValidateTransition(app.Status, domain.StatusAllocating); err != nil {
			return err
		}

		pool, err := m.GetFundPool()
		if err != nil {
			return err
		}

		now := s.now()

		// Transition to allocating
		app.Status = domain.StatusAllocating
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}

		alloc := &domain.Allocation{
			ID:            m.NextID("ALLOC"),
			ApplicationID: appID,
			EnterpriseID:  app.EnterpriseID,
			Amount:        app.ApprovedAmount,
			Status:        domain.AllocationPending,
			Attempt:       1,
			CreatedAt:     now,
		}

		// Execute disbursement: account must be valid
		if !app.Account.IsValid() {
			alloc.Status = domain.AllocationFailed
			alloc.Error = "enterprise account is invalid or has changed"
			if err := m.PutAllocation(alloc); err != nil {
				return err
			}
			// Roll back: release the reservation so funds are available for other enterprises
			pool.ReservedAmount -= app.ApprovedAmount
			pool.Version++
			if err := m.PutFundPool(pool); err != nil {
				return err
			}
			app.Status = domain.StatusAllocFailed
			app.Version++
			app.UpdatedAt = now
			if err := m.PutApplication(app); err != nil {
				return err
			}
			m.AppendLog(s.newLog(m, actorID, "fiscal", "allocation_failed",
				"allocation", alloc.ID,
				fmt.Sprintf("app=%s error=%s reservation_released=%d",
					appID, alloc.Error, app.ApprovedAmount)))
			result = alloc
			return nil
		}

		// Success: move from reserved to allocated
		pool.ReservedAmount -= app.ApprovedAmount
		pool.AllocatedAmount += app.ApprovedAmount
		pool.Version++
		if err := m.PutFundPool(pool); err != nil {
			return err
		}
		alloc.Status = domain.AllocationSuccess
		executedAt := now
		alloc.ExecutedAt = &executedAt
		if err := m.PutAllocation(alloc); err != nil {
			return err
		}
		app.Status = domain.StatusAllocated
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, actorID, "fiscal", "allocation_success",
			"allocation", alloc.ID,
			fmt.Sprintf("app=%s amount=%d", appID, app.ApprovedAmount)))
		result = alloc
		return nil
	})
	return result, err
}

// RetryAllocation retries a failed allocation after the enterprise has corrected
// its account. The pool is re-checked for available funds before disbursement.
func (s *Service) RetryAllocation(ctx context.Context, allocID, actorID string) error {
	return s.store.Mutate(ctx, func(m store.Mutator) error {
		alloc, err := m.GetAllocation(allocID)
		if err != nil {
			return err
		}
		if alloc.Status != domain.AllocationFailed {
			return fmt.Errorf("%w: allocation is not in failed state", domain.ErrInvalidTransition)
		}

		app, err := m.GetApplication(alloc.ApplicationID)
		if err != nil {
			return err
		}
		if err := domain.ValidateTransition(app.Status, domain.StatusAllocating); err != nil {
			return err
		}

		pool, err := m.GetFundPool()
		if err != nil {
			return err
		}
		if pool.Available() < alloc.Amount {
			return fmt.Errorf("%w: available=%d needed=%d",
				domain.ErrInsufficientFunds, pool.Available(), alloc.Amount)
		}

		now := s.now()
		app.Status = domain.StatusAllocating
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}
		alloc.Attempt++
		alloc.Status = domain.AllocationPending
		alloc.Error = ""
		if err := m.PutAllocation(alloc); err != nil {
			return err
		}

		if !app.Account.IsValid() {
			alloc.Status = domain.AllocationFailed
			alloc.Error = "enterprise account is still invalid"
			if err := m.PutAllocation(alloc); err != nil {
				return err
			}
			app.Status = domain.StatusAllocFailed
			app.Version++
			app.UpdatedAt = now
			if err := m.PutApplication(app); err != nil {
				return err
			}
			m.AppendLog(s.newLog(m, actorID, "fiscal", "allocation_retry_failed",
				"allocation", alloc.ID,
				fmt.Sprintf("app=%s attempt=%d", alloc.ApplicationID, alloc.Attempt)))
			return nil
		}

		// Success
		pool.AllocatedAmount += alloc.Amount
		pool.Version++
		if err := m.PutFundPool(pool); err != nil {
			return err
		}
		alloc.Status = domain.AllocationSuccess
		executedAt := now
		alloc.ExecutedAt = &executedAt
		if err := m.PutAllocation(alloc); err != nil {
			return err
		}
		app.Status = domain.StatusAllocated
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, actorID, "fiscal", "allocation_retry_success",
			"allocation", alloc.ID,
			fmt.Sprintf("app=%s amount=%d attempt=%d", alloc.ApplicationID, alloc.Amount, alloc.Attempt)))
		return nil
	})
}

// ListPendingAllocations returns all failed allocations awaiting retry.
func (s *Service) ListPendingAllocations(ctx context.Context) ([]*domain.Allocation, error) {
	return s.store.ListPendingAllocations(ctx)
}
