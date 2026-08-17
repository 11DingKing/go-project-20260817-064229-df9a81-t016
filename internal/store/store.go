package store

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"time"

	"supplyfund/internal/domain"
)

// Store is the read-side persistence interface.
type Store interface {
	GetApplication(ctx context.Context, id string) (*domain.Application, error)
	ListApplications(ctx context.Context, enterpriseID string, status domain.ApplicationStatus) ([]*domain.Application, error)
	ListReviewsByApplication(ctx context.Context, appID string) ([]*domain.Review, error)
	GetFundPool(ctx context.Context) (*domain.FundPool, error)
	GetActiveWindow(ctx context.Context) (*domain.ApplicationWindow, error)
	ListPendingAllocations(ctx context.Context) ([]*domain.Allocation, error)
	ListLogs(ctx context.Context, limit int) ([]*domain.OperationLog, error)
	Mutate(ctx context.Context, fn func(Mutator) error) error
}

// Mutator provides atomic read-write access within a Mutate transaction.
// All operations on a Mutator are serialized by the store's write lock.
type Mutator interface {
	GetApplication(id string) (*domain.Application, error)
	GetApplicationByEnterpriseAndProject(enterpriseID, projectName string) (*domain.Application, error)
	ListApplications() []*domain.Application
	PutApplication(app *domain.Application) error
	GetReviewsByApplication(appID string) []*domain.Review
	PutReview(review *domain.Review) error
	GetFundPool() (*domain.FundPool, error)
	PutFundPool(pool *domain.FundPool) error
	GetActiveWindow() (*domain.ApplicationWindow, error)
	PutWindow(window *domain.ApplicationWindow) error
	DeactivateAllWindows()
	GetAllocation(id string) (*domain.Allocation, error)
	PutAllocation(alloc *domain.Allocation) error
	ListAllocationsByEnterprise(enterpriseID string) []*domain.Allocation
	AppendLog(entry *domain.OperationLog) error
	NextID(prefix string) string
}

// memStore is a concurrency-safe in-memory store with optional JSON file persistence.
type memStore struct {
	mu           sync.Mutex
	applications map[string]*domain.Application
	reviews      map[string][]*domain.Review
	reviewIndex  map[string]*domain.Review
	fundPool     *domain.FundPool
	windows      map[string]*domain.ApplicationWindow
	allocations  map[string]*domain.Allocation
	logs         []*domain.OperationLog
	idCounter    int64
	persistFile  string
}

// New creates a new in-memory store. If persistFile is non-empty, state is
// loaded from the file on startup and written back on every successful mutation.
func New(persistFile string) Store {
	s := &memStore{
		applications: make(map[string]*domain.Application),
		reviews:      make(map[string][]*domain.Review),
		reviewIndex:  make(map[string]*domain.Review),
		fundPool:     &domain.FundPool{},
		windows:      make(map[string]*domain.ApplicationWindow),
		allocations:  make(map[string]*domain.Allocation),
		persistFile:  persistFile,
	}
	if persistFile != "" {
		s.load()
	}
	return s
}

type persistData struct {
	Applications []*domain.Application       `json:"applications"`
	Reviews      []*domain.Review            `json:"reviews"`
	FundPool     *domain.FundPool            `json:"fund_pool"`
	Windows      []*domain.ApplicationWindow `json:"windows"`
	Allocations  []*domain.Allocation        `json:"allocations"`
	Logs         []*domain.OperationLog      `json:"logs"`
	IDCounter    int64                       `json:"id_counter"`
}

func (s *memStore) load() {
	data, err := os.ReadFile(s.persistFile)
	if err != nil {
		return
	}
	var pd persistData
	if err := json.Unmarshal(data, &pd); err != nil {
		return
	}
	for _, app := range pd.Applications {
		s.applications[app.ID] = app
	}
	for _, r := range pd.Reviews {
		s.reviews[r.ApplicationID] = append(s.reviews[r.ApplicationID], r)
		s.reviewIndex[r.ID] = r
	}
	if pd.FundPool != nil {
		s.fundPool = pd.FundPool
	}
	for _, w := range pd.Windows {
		s.windows[w.ID] = w
	}
	for _, a := range pd.Allocations {
		s.allocations[a.ID] = a
	}
	s.logs = pd.Logs
	s.idCounter = pd.IDCounter
}

func (s *memStore) persist() {
	if s.persistFile == "" {
		return
	}
	var pd persistData
	for _, app := range s.applications {
		pd.Applications = append(pd.Applications, app)
	}
	for _, reviews := range s.reviews {
		pd.Reviews = append(pd.Reviews, reviews...)
	}
	pd.FundPool = s.fundPool
	for _, w := range s.windows {
		pd.Windows = append(pd.Windows, w)
	}
	for _, a := range s.allocations {
		pd.Allocations = append(pd.Allocations, a)
	}
	pd.Logs = s.logs
	pd.IDCounter = s.idCounter
	data, err := json.MarshalIndent(pd, "", "  ")
	if err != nil {
		return
	}
	tmp := s.persistFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.persistFile)
}

// ---- Read methods (return copies) ----

func (s *memStore) GetApplication(ctx context.Context, id string) (*domain.Application, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.applications[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *app
	return &cp, nil
}

func (s *memStore) ListApplications(ctx context.Context, enterpriseID string, status domain.ApplicationStatus) ([]*domain.Application, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []*domain.Application
	for _, app := range s.applications {
		if enterpriseID != "" && app.EnterpriseID != enterpriseID {
			continue
		}
		if status != "" && app.Status != status {
			continue
		}
		cp := *app
		result = append(result, &cp)
	}
	return result, nil
}

func (s *memStore) ListReviewsByApplication(ctx context.Context, appID string) ([]*domain.Review, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reviews := s.reviews[appID]
	result := make([]*domain.Review, len(reviews))
	for i, r := range reviews {
		cp := *r
		result[i] = &cp
	}
	return result, nil
}

func (s *memStore) GetFundPool(ctx context.Context) (*domain.FundPool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *s.fundPool
	return &cp, nil
}

func (s *memStore) GetActiveWindow(ctx context.Context) (*domain.ApplicationWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.windows {
		if w.Active {
			cp := *w
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (s *memStore) ListPendingAllocations(ctx context.Context) ([]*domain.Allocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []*domain.Allocation
	for _, a := range s.allocations {
		if a.Status == domain.AllocationFailed {
			cp := *a
			result = append(result, &cp)
		}
	}
	return result, nil
}

func (s *memStore) ListLogs(ctx context.Context, limit int) ([]*domain.OperationLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := len(s.logs)
	if limit <= 0 || limit > total {
		limit = total
	}
	start := total - limit
	result := make([]*domain.OperationLog, limit)
	for i := 0; i < limit; i++ {
		cp := *s.logs[start+i]
		result[i] = &cp
	}
	return result, nil
}

// ---- Mutation entry point ----

func (s *memStore) Mutate(ctx context.Context, fn func(Mutator) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := &memMutator{s: s}
	if err := fn(m); err != nil {
		return err
	}
	s.persist()
	return nil
}

// ---- Mutator implementation ----

type memMutator struct {
	s *memStore
}

func (m *memMutator) GetApplication(id string) (*domain.Application, error) {
	app, ok := m.s.applications[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *app
	return &cp, nil
}

func (m *memMutator) GetApplicationByEnterpriseAndProject(enterpriseID, projectName string) (*domain.Application, error) {
	for _, app := range m.s.applications {
		if app.EnterpriseID == enterpriseID && app.ProjectName == projectName && app.Status.IsActive() {
			cp := *app
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *memMutator) ListApplications() []*domain.Application {
	result := make([]*domain.Application, 0, len(m.s.applications))
	for _, app := range m.s.applications {
		cp := *app
		result = append(result, &cp)
	}
	return result
}

func (m *memMutator) PutApplication(app *domain.Application) error {
	cp := *app
	m.s.applications[app.ID] = &cp
	return nil
}

func (m *memMutator) GetReviewsByApplication(appID string) []*domain.Review {
	reviews := m.s.reviews[appID]
	result := make([]*domain.Review, len(reviews))
	for i, r := range reviews {
		cp := *r
		result[i] = &cp
	}
	return result
}

func (m *memMutator) PutReview(review *domain.Review) error {
	cp := *review
	list := m.s.reviews[review.ApplicationID]
	for i, r := range list {
		if r.ExpertID == review.ExpertID {
			list[i] = &cp
			m.s.reviewIndex[review.ID] = &cp
			return nil
		}
	}
	m.s.reviews[review.ApplicationID] = append(list, &cp)
	m.s.reviewIndex[review.ID] = &cp
	return nil
}

func (m *memMutator) GetFundPool() (*domain.FundPool, error) {
	cp := *m.s.fundPool
	return &cp, nil
}

func (m *memMutator) PutFundPool(pool *domain.FundPool) error {
	cp := *pool
	m.s.fundPool = &cp
	return nil
}

func (m *memMutator) GetActiveWindow() (*domain.ApplicationWindow, error) {
	for _, w := range m.s.windows {
		if w.Active {
			cp := *w
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *memMutator) PutWindow(window *domain.ApplicationWindow) error {
	cp := *window
	m.s.windows[window.ID] = &cp
	return nil
}

func (m *memMutator) DeactivateAllWindows() {
	for id, w := range m.s.windows {
		cp := *w
		cp.Active = false
		m.s.windows[id] = &cp
	}
}

func (m *memMutator) GetAllocation(id string) (*domain.Allocation, error) {
	alloc, ok := m.s.allocations[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *alloc
	return &cp, nil
}

func (m *memMutator) PutAllocation(alloc *domain.Allocation) error {
	cp := *alloc
	m.s.allocations[alloc.ID] = &cp
	return nil
}

func (m *memMutator) ListAllocationsByEnterprise(enterpriseID string) []*domain.Allocation {
	var result []*domain.Allocation
	for _, a := range m.s.allocations {
		if a.EnterpriseID == enterpriseID && a.Status == domain.AllocationSuccess {
			cp := *a
			result = append(result, &cp)
		}
	}
	return result
}

func (m *memMutator) AppendLog(entry *domain.OperationLog) error {
	cp := *entry
	m.s.logs = append(m.s.logs, &cp)
	return nil
}

func (m *memMutator) NextID(prefix string) string {
	m.s.idCounter++
	return prefix + "-" + strconv.FormatInt(m.s.idCounter, 36)
}

// Compile-time assertion that memStore implements Store.
var _ Store = (*memStore)(nil)

// now is a package-level helper for default timestamps in store-level operations.
var now = func() time.Time { return time.Now() }
