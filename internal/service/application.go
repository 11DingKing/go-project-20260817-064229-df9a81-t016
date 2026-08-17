package service

import (
	"context"
	"fmt"

	"supplyfund/internal/domain"
	"supplyfund/internal/store"
)

// SubmitRequest is the input for submitting a new application.
type SubmitRequest struct {
	EnterpriseID     string
	ProjectName      string
	ProjectType      string
	Description      string
	RequestedAmount  int64
	CapacityCommit   int
	EmploymentCommit int
	Materials        []domain.Material
	Account          domain.AccountInfo
}

// SubmitApplication validates and creates a new application in submitted status.
func (s *Service) SubmitApplication(ctx context.Context, req SubmitRequest) (*domain.Application, error) {
	if req.EnterpriseID == "" || req.ProjectName == "" {
		return nil, fmt.Errorf("%w: enterprise_id and project_name are required", domain.ErrInvalidInput)
	}
	if req.RequestedAmount <= 0 {
		return nil, fmt.Errorf("%w: requested_amount must be positive", domain.ErrInvalidInput)
	}
	if req.CapacityCommit <= 0 || req.EmploymentCommit <= 0 {
		return nil, fmt.Errorf("%w: capacity and employment commitments must be positive", domain.ErrInvalidInput)
	}
	if err := domain.ValidateMaterials(req.Materials); err != nil {
		return nil, err
	}

	var result *domain.Application
	err := s.store.Mutate(ctx, func(m store.Mutator) error {
		window, err := m.GetActiveWindow()
		if err != nil {
			return domain.ErrWindowClosed
		}
		if !window.IsOpen(s.now()) {
			return domain.ErrWindowClosed
		}
		if _, err := m.GetApplicationByEnterpriseAndProject(req.EnterpriseID, req.ProjectName); err == nil {
			return domain.ErrDuplicateApplication
		}

		now := s.now()
		app := &domain.Application{
			ID:               m.NextID("APP"),
			EnterpriseID:     req.EnterpriseID,
			ProjectName:      req.ProjectName,
			ProjectType:      req.ProjectType,
			Description:      req.Description,
			RequestedAmount:  req.RequestedAmount,
			CapacityCommit:   req.CapacityCommit,
			EmploymentCommit: req.EmploymentCommit,
			Materials:        req.Materials,
			Status:           domain.StatusSubmitted,
			SubmittedAt:      &now,
			Account:          req.Account,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if err := m.PutApplication(app); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, req.EnterpriseID, "enterprise", "submit_application",
			"application", app.ID,
			fmt.Sprintf("project=%s amount=%d capacity=%d employment=%d",
				req.ProjectName, req.RequestedAmount, req.CapacityCommit, req.EmploymentCommit)))
		result = app
		return nil
	})
	return result, err
}

// GetApplication retrieves an application by ID.
func (s *Service) GetApplication(ctx context.Context, id string) (*domain.Application, error) {
	return s.store.GetApplication(ctx, id)
}

// ListApplications lists applications, optionally filtered by enterprise and/or status.
func (s *Service) ListApplications(ctx context.Context, enterpriseID string, status domain.ApplicationStatus) ([]*domain.Application, error) {
	return s.store.ListApplications(ctx, enterpriseID, status)
}

// WithdrawApplication withdraws a submitted or under-review application.
func (s *Service) WithdrawApplication(ctx context.Context, id, actorID string) error {
	return s.store.Mutate(ctx, func(m store.Mutator) error {
		app, err := m.GetApplication(id)
		if err != nil {
			return err
		}
		if err := domain.ValidateTransition(app.Status, domain.StatusWithdrawn); err != nil {
			return err
		}
		now := s.now()
		app.Status = domain.StatusWithdrawn
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, actorID, "enterprise", "withdraw_application", "application", id, ""))
		return nil
	})
}

// UpdateAccount updates the disbursement account for an application.
func (s *Service) UpdateAccount(ctx context.Context, appID string, account domain.AccountInfo, actorID string) error {
	if !account.IsValid() {
		return fmt.Errorf("%w: account information is incomplete", domain.ErrInvalidInput)
	}
	return s.store.Mutate(ctx, func(m store.Mutator) error {
		app, err := m.GetApplication(appID)
		if err != nil {
			return err
		}
		app.Account = account
		app.Version++
		app.UpdatedAt = s.now()
		if err := m.PutApplication(app); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, actorID, "enterprise", "update_account", "application", appID,
			fmt.Sprintf("bank=%s acct=%s", account.BankName, account.AccountNo)))
		return nil
	})
}
