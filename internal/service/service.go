package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"supplyfund/internal/domain"
	"supplyfund/internal/store"
)

// Config holds parameters for constructing a Service.
type Config struct {
	FundPoolTotal       int64
	FundPoolCap         int64
	WindowDurationHours int
}

// Service orchestrates all business operations on top of a Store.
type Service struct {
	store store.Store
	now   func() time.Time
}

// New creates a Service and seeds the fund pool if it is empty.
func New(s store.Store, cfg Config) *Service {
	svc := &Service{store: s, now: time.Now}
	_ = s.Mutate(context.Background(), func(m store.Mutator) error {
		pool, err := m.GetFundPool()
		if err == nil && pool.TotalAmount == 0 {
			m.PutFundPool(&domain.FundPool{
				TotalAmount:         cfg.FundPoolTotal,
				SingleEnterpriseCap: cfg.FundPoolCap,
			})
		}
		return nil
	})
	return svc
}

// SetNow overrides the clock (for testing).
func (s *Service) SetNow(fn func() time.Time) {
	s.now = fn
}

// GetFundPool returns the current fund pool state.
func (s *Service) GetFundPool(ctx context.Context) (*domain.FundPool, error) {
	return s.store.GetFundPool(ctx)
}

// ConfigureFundPool updates the pool total and single-enterprise cap.
func (s *Service) ConfigureFundPool(ctx context.Context, total, cap int64, actorID string) error {
	if total <= 0 || cap <= 0 {
		return fmt.Errorf("%w: total and cap must be positive", domain.ErrInvalidInput)
	}
	return s.store.Mutate(ctx, func(m store.Mutator) error {
		pool, err := m.GetFundPool()
		if err != nil {
			pool = &domain.FundPool{}
		}
		if total < pool.AllocatedAmount+pool.ReservedAmount {
			return fmt.Errorf("%w: new total %d is below committed %d",
				domain.ErrInvalidInput, total, pool.AllocatedAmount+pool.ReservedAmount)
		}
		pool.TotalAmount = total
		pool.SingleEnterpriseCap = cap
		pool.Version++
		if err := m.PutFundPool(pool); err != nil {
			return err
		}
		m.AppendLog(s.newLog(m, actorID, "admin", "configure_fund_pool", "fund_pool", "pool",
			fmt.Sprintf("total=%d cap=%d", total, cap)))
		return nil
	})
}

// CreateWindow creates a new application window and deactivates all previous ones.
func (s *Service) CreateWindow(ctx context.Context, openAt, closeAt time.Time) (*domain.ApplicationWindow, error) {
	if !closeAt.After(openAt) {
		return nil, fmt.Errorf("%w: close_at must be after open_at", domain.ErrInvalidInput)
	}
	var result *domain.ApplicationWindow
	err := s.store.Mutate(ctx, func(m store.Mutator) error {
		m.DeactivateAllWindows()
		w := &domain.ApplicationWindow{
			ID:      m.NextID("WIN"),
			OpenAt:  openAt,
			CloseAt: closeAt,
			Active:  true,
		}
		if err := m.PutWindow(w); err != nil {
			return err
		}
		result = w
		return nil
	})
	return result, err
}

// GetActiveWindow returns the currently active submission window.
func (s *Service) GetActiveWindow(ctx context.Context) (*domain.ApplicationWindow, error) {
	return s.store.GetActiveWindow(ctx)
}

// ListLogs returns the most recent operation log entries.
func (s *Service) ListLogs(ctx context.Context, limit int) ([]*domain.OperationLog, error) {
	return s.store.ListLogs(ctx, limit)
}

// newLog creates an operation log entry inside a Mutate transaction.
func (s *Service) newLog(m store.Mutator, actorID, role, action, entityType, entityID, details string) *domain.OperationLog {
	return &domain.OperationLog{
		ID:         m.NextID("LOG"),
		Timestamp:  s.now(),
		ActorID:    actorID,
		ActorRole:  role,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Details:    details,
	}
}

// IsBusinessError reports whether err is a known domain-level error.
func IsBusinessError(err error) bool {
	return errors.Is(err, domain.ErrNotFound) ||
		errors.Is(err, domain.ErrInvalidTransition) ||
		errors.Is(err, domain.ErrWindowClosed) ||
		errors.Is(err, domain.ErrMaterialsIncomplete) ||
		errors.Is(err, domain.ErrDuplicateApplication) ||
		errors.Is(err, domain.ErrInsufficientFunds) ||
		errors.Is(err, domain.ErrCapExceeded) ||
		errors.Is(err, domain.ErrInvalidInput) ||
		errors.Is(err, domain.ErrAccountInvalid)
}
