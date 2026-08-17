package transport

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"supplyfund/internal/domain"
	"supplyfund/internal/service"
)

// Handler wraps a Service with HTTP endpoints.
type Handler struct {
	svc *service.Service
	mux *http.ServeMux
}

// New creates a new HTTP handler.
func New(svc *service.Service) *Handler {
	h := &Handler{svc: svc, mux: http.NewServeMux()}
	h.register()
	return h
}

func (h *Handler) register() {
	h.mux.HandleFunc("GET /api/health", h.health)
	h.mux.HandleFunc("POST /api/applications", h.submitApplication)
	h.mux.HandleFunc("GET /api/applications", h.listApplications)
	h.mux.HandleFunc("GET /api/applications/{id}", h.getApplication)
	h.mux.HandleFunc("POST /api/applications/{id}/withdraw", h.withdrawApplication)
	h.mux.HandleFunc("PUT /api/applications/{id}/account", h.updateAccount)
	h.mux.HandleFunc("POST /api/applications/{id}/reviews", h.submitReview)
	h.mux.HandleFunc("GET /api/applications/{id}/reviews", h.listReviews)
	h.mux.HandleFunc("POST /api/applications/{id}/approve", h.approveApplication)
	h.mux.HandleFunc("POST /api/applications/{id}/reject", h.rejectApplication)
	h.mux.HandleFunc("POST /api/applications/{id}/allocate", h.allocateApplication)
	h.mux.HandleFunc("GET /api/allocations/pending", h.listPendingAllocations)
	h.mux.HandleFunc("POST /api/allocations/{id}/retry", h.retryAllocation)
	h.mux.HandleFunc("GET /api/fund-pool", h.getFundPool)
	h.mux.HandleFunc("PUT /api/fund-pool", h.configureFundPool)
	h.mux.HandleFunc("POST /api/windows", h.createWindow)
	h.mux.HandleFunc("GET /api/windows/active", h.getActiveWindow)
	h.mux.HandleFunc("GET /api/logs", h.listLogs)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidTransition):
		status = http.StatusConflict
	case errors.Is(err, domain.ErrWindowClosed):
		status = http.StatusForbidden
	case errors.Is(err, domain.ErrMaterialsIncomplete):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrDuplicateApplication):
		status = http.StatusConflict
	case errors.Is(err, domain.ErrInsufficientFunds):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrCapExceeded):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrInvalidInput):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrAccountInvalid):
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) submitApplication(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EnterpriseID     string             `json:"enterprise_id"`
		ProjectName      string             `json:"project_name"`
		ProjectType      string             `json:"project_type"`
		Description      string             `json:"description"`
		RequestedAmount  int64              `json:"requested_amount"`
		CapacityCommit   int                `json:"capacity_commit"`
		EmploymentCommit int                `json:"employment_commit"`
		Materials        []domain.Material  `json:"materials"`
		Account          domain.AccountInfo `json:"account"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	app, err := h.svc.SubmitApplication(r.Context(), service.SubmitRequest{
		EnterpriseID:     req.EnterpriseID,
		ProjectName:      req.ProjectName,
		ProjectType:      req.ProjectType,
		Description:      req.Description,
		RequestedAmount:  req.RequestedAmount,
		CapacityCommit:   req.CapacityCommit,
		EmploymentCommit: req.EmploymentCommit,
		Materials:        req.Materials,
		Account:          req.Account,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, app)
}

func (h *Handler) getApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	app, err := h.svc.GetApplication(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (h *Handler) listApplications(w http.ResponseWriter, r *http.Request) {
	entID := r.URL.Query().Get("enterprise_id")
	status := domain.ApplicationStatus(r.URL.Query().Get("status"))
	apps, err := h.svc.ListApplications(r.Context(), entID, status)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apps)
}

func (h *Handler) withdrawApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actorID := r.Header.Get("X-Actor-ID")
	if err := h.svc.WithdrawApplication(r.Context(), id, actorID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "withdrawn"})
}

func (h *Handler) updateAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var acct domain.AccountInfo
	if err := json.NewDecoder(r.Body).Decode(&acct); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	actorID := r.Header.Get("X-Actor-ID")
	if err := h.svc.UpdateAccount(r.Context(), id, acct, actorID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *Handler) submitReview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		ExpertID       string `json:"expert_id"`
		Score          int    `json:"score"`
		Opinion        string `json:"opinion"`
		Recommendation string `json:"recommendation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	review, err := h.svc.SubmitReview(r.Context(), service.ReviewRequest{
		ApplicationID:  id,
		ExpertID:       req.ExpertID,
		Score:          req.Score,
		Opinion:        req.Opinion,
		Recommendation: req.Recommendation,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, review)
}

func (h *Handler) listReviews(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	reviews, err := h.svc.ListReviews(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reviews)
}

func (h *Handler) approveApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		ApprovedAmount int64 `json:"approved_amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	actorID := r.Header.Get("X-Actor-ID")
	if err := h.svc.ApproveApplication(r.Context(), service.ApproveRequest{
		ApplicationID:  id,
		ApprovedAmount: req.ApprovedAmount,
		ActorID:        actorID,
	}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "approved"})
}

func (h *Handler) rejectApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	actorID := r.Header.Get("X-Actor-ID")
	if err := h.svc.RejectApplication(r.Context(), id, req.Reason, actorID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rejected"})
}

func (h *Handler) allocateApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actorID := r.Header.Get("X-Actor-ID")
	alloc, err := h.svc.ExecuteAllocation(r.Context(), id, actorID)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if alloc.Status == domain.AllocationFailed {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, alloc)
}

func (h *Handler) listPendingAllocations(w http.ResponseWriter, r *http.Request) {
	allocs, err := h.svc.ListPendingAllocations(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, allocs)
}

func (h *Handler) retryAllocation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actorID := r.Header.Get("X-Actor-ID")
	if err := h.svc.RetryAllocation(r.Context(), id, actorID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "retried"})
}

func (h *Handler) getFundPool(w http.ResponseWriter, r *http.Request) {
	pool, err := h.svc.GetFundPool(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pool)
}

func (h *Handler) configureFundPool(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Total int64 `json:"total_amount"`
		Cap   int64 `json:"single_enterprise_cap"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	actorID := r.Header.Get("X-Actor-ID")
	if err := h.svc.ConfigureFundPool(r.Context(), req.Total, req.Cap, actorID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "configured"})
}

func (h *Handler) createWindow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OpenAt  string `json:"open_at"`
		CloseAt string `json:"close_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err))
		return
	}
	openAt, err := parseTime(req.OpenAt)
	if err != nil {
		writeError(w, fmt.Errorf("%w: invalid open_at: %v", domain.ErrInvalidInput, err))
		return
	}
	closeAt, err := parseTime(req.CloseAt)
	if err != nil {
		writeError(w, fmt.Errorf("%w: invalid close_at: %v", domain.ErrInvalidInput, err))
		return
	}
	window, err := h.svc.CreateWindow(r.Context(), openAt, closeAt)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, window)
}

func (h *Handler) getActiveWindow(w http.ResponseWriter, r *http.Request) {
	window, err := h.svc.GetActiveWindow(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, window)
}

func (h *Handler) listLogs(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	logs, err := h.svc.ListLogs(r.Context(), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func parseTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, s)
}
