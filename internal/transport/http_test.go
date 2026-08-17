package transport

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"supplyfund/internal/domain"
	"supplyfund/internal/service"
	"supplyfund/internal/store"
)

func setupHandler(t *testing.T) (*Handler, *service.Service) {
	t.Helper()
	st := store.New("")
	svc := service.New(st, service.Config{
		FundPoolTotal:       10_000_000,
		FundPoolCap:         4_000_000,
		WindowDurationHours: 720,
	})
	now := time.Now()
	_, _ = svc.CreateWindow(t.Context(), now.Add(-time.Hour), now.Add(24*time.Hour))
	return New(svc), svc
}

func doRequest(t *testing.T, h http.Handler, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("X-Actor-ID", "tester")
	req.Header.Set("X-Actor-Role", "enterprise")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestHTTPHealth(t *testing.T) {
	h, _ := setupHandler(t)
	w := doRequest(t, h, "GET", "/api/health", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHTTPSubmitApplication(t *testing.T) {
	h, _ := setupHandler(t)
	body := map[string]interface{}{
		"enterprise_id":     "ENT-1",
		"project_name":      "HTTP Project",
		"project_type":      "battery",
		"description":       "desc",
		"requested_amount":  1000000,
		"capacity_commit":   1000,
		"employment_commit": 50,
		"materials": []map[string]string{
			{"type": "project_plan", "content": "p"},
			{"type": "capacity_proof", "content": "p"},
			{"type": "employment_commitment", "content": "p"},
			{"type": "financial_statement", "content": "p"},
		},
		"account": map[string]string{
			"bank_name": "ICBC", "account_no": "123", "account_name": "ENT",
		},
	}
	w := doRequest(t, h, "POST", "/api/applications", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var app domain.Application
	_ = json.Unmarshal(w.Body.Bytes(), &app)
	if app.Status != domain.StatusSubmitted {
		t.Errorf("expected submitted, got %s", app.Status)
	}
}

func TestHTTPFullLifecycle(t *testing.T) {
	h, _ := setupHandler(t)

	// Submit
	submitBody := map[string]interface{}{
		"enterprise_id": "ENT-1", "project_name": "Life", "project_type": "battery",
		"requested_amount": 1000000, "capacity_commit": 1000, "employment_commit": 50,
		"materials": []map[string]string{
			{"type": "project_plan", "content": "p"},
			{"type": "capacity_proof", "content": "p"},
			{"type": "employment_commitment", "content": "p"},
			{"type": "financial_statement", "content": "p"},
		},
		"account": map[string]string{
			"bank_name": "ICBC", "account_no": "123", "account_name": "ENT",
		},
	}
	w := doRequest(t, h, "POST", "/api/applications", submitBody)
	if w.Code != http.StatusCreated {
		t.Fatalf("submit: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var app domain.Application
	_ = json.Unmarshal(w.Body.Bytes(), &app)

	// Review
	reviewBody := map[string]interface{}{
		"expert_id": "EXP-1", "score": 90, "opinion": "good",
		"recommendation": "approve",
	}
	w = doRequest(t, h, "POST", "/api/applications/"+app.ID+"/reviews", reviewBody)
	if w.Code != http.StatusCreated {
		t.Fatalf("review: expected 201, got %d: %s", w.Code, w.Body.String())
	}

	// Approve
	approveBody := map[string]interface{}{"approved_amount": 800000}
	w = doRequest(t, h, "POST", "/api/applications/"+app.ID+"/approve", approveBody)
	if w.Code != http.StatusOK {
		t.Fatalf("approve: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Allocate
	w = doRequest(t, h, "POST", "/api/applications/"+app.ID+"/allocate", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("allocate: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var alloc domain.Allocation
	_ = json.Unmarshal(w.Body.Bytes(), &alloc)
	if alloc.Status != domain.AllocationSuccess {
		t.Errorf("expected success, got %s", alloc.Status)
	}

	// Verify via GET
	w = doRequest(t, h, "GET", "/api/applications/"+app.ID, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get app: expected 200, got %d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &app)
	if app.Status != domain.StatusAllocated {
		t.Errorf("expected allocated, got %s", app.Status)
	}
}

func TestHTTPDuplicateReturns409(t *testing.T) {
	h, _ := setupHandler(t)
	body := map[string]interface{}{
		"enterprise_id": "ENT-1", "project_name": "Dup", "project_type": "battery",
		"requested_amount": 1000000, "capacity_commit": 1000, "employment_commit": 50,
		"materials": []map[string]string{
			{"type": "project_plan", "content": "p"},
			{"type": "capacity_proof", "content": "p"},
			{"type": "employment_commitment", "content": "p"},
			{"type": "financial_statement", "content": "p"},
		},
		"account": map[string]string{
			"bank_name": "ICBC", "account_no": "123", "account_name": "ENT",
		},
	}
	w := doRequest(t, h, "POST", "/api/applications", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("first submit: expected 201, got %d", w.Code)
	}
	w = doRequest(t, h, "POST", "/api/applications", body)
	if w.Code != http.StatusConflict {
		t.Errorf("expected 409 for duplicate, got %d", w.Code)
	}
}

func TestHTTPFundPoolAndLogs(t *testing.T) {
	h, _ := setupHandler(t)

	// Get fund pool
	w := doRequest(t, h, "GET", "/api/fund-pool", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("fund-pool: expected 200, got %d", w.Code)
	}
	var pool domain.FundPool
	_ = json.Unmarshal(w.Body.Bytes(), &pool)
	if pool.TotalAmount != 10_000_000 {
		t.Errorf("expected 10000000, got %d", pool.TotalAmount)
	}

	// Configure fund pool
	cfgBody := map[string]interface{}{"total_amount": 20_000_000, "single_enterprise_cap": 8_000_000}
	w = doRequest(t, h, "PUT", "/api/fund-pool", cfgBody)
	if w.Code != http.StatusOK {
		t.Fatalf("configure pool: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Get logs
	w = doRequest(t, h, "GET", "/api/logs?limit=10", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("logs: expected 200, got %d", w.Code)
	}
}

func TestHTTPAllocationFailureRetry(t *testing.T) {
	h, _ := setupHandler(t)

	// Submit with invalid account
	submitBody := map[string]interface{}{
		"enterprise_id": "ENT-1", "project_name": "FailProj", "project_type": "battery",
		"requested_amount": 1000000, "capacity_commit": 1000, "employment_commit": 50,
		"materials": []map[string]string{
			{"type": "project_plan", "content": "p"},
			{"type": "capacity_proof", "content": "p"},
			{"type": "employment_commitment", "content": "p"},
			{"type": "financial_statement", "content": "p"},
		},
		"account": map[string]string{},
	}
	w := doRequest(t, h, "POST", "/api/applications", submitBody)
	if w.Code != http.StatusCreated {
		t.Fatalf("submit: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var app domain.Application
	_ = json.Unmarshal(w.Body.Bytes(), &app)

	// Review (required before approve)
	w = doRequest(t, h, "POST", "/api/applications/"+app.ID+"/reviews", map[string]interface{}{
		"expert_id": "EXP-1", "score": 80, "opinion": "ok", "recommendation": "approve",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("review: expected 201, got %d: %s", w.Code, w.Body.String())
	}

	// Approve
	w = doRequest(t, h, "POST", "/api/applications/"+app.ID+"/approve", map[string]interface{}{"approved_amount": 500000})
	if w.Code != http.StatusOK {
		t.Fatalf("approve: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Allocate - should fail
	w = doRequest(t, h, "POST", "/api/applications/"+app.ID+"/allocate", nil)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("allocate: expected 422, got %d: %s", w.Code, w.Body.String())
	}
	var alloc domain.Allocation
	_ = json.Unmarshal(w.Body.Bytes(), &alloc)
	if alloc.Status != domain.AllocationFailed {
		t.Fatalf("expected failed, got %s", alloc.Status)
	}

	// List pending
	w = doRequest(t, h, "GET", "/api/allocations/pending", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pending: expected 200, got %d", w.Code)
	}

	// Update account
	w = doRequest(t, h, "PUT", "/api/applications/"+app.ID+"/account", map[string]string{
		"bank_name": "CCB", "account_no": "456", "account_name": "ENT-1",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("update account: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Retry
	w = doRequest(t, h, "POST", "/api/allocations/"+alloc.ID+"/retry", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("retry: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify allocated
	w = doRequest(t, h, "GET", "/api/applications/"+app.ID, nil)
	_ = json.Unmarshal(w.Body.Bytes(), &app)
	if app.Status != domain.StatusAllocated {
		t.Errorf("expected allocated after retry, got %s", app.Status)
	}
}
