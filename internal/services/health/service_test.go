package health_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"home-backend/internal/services/health"
)

func TestHealthEndpoints(t *testing.T) {
	svc := health.New(func() int { return 3 })
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	t.Run("GET /healthz", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if body["status"] != "up" {
			t.Fatalf("expected status 'up', got '%s'", body["status"])
		}
	})

	t.Run("GET /readyz", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if body["status"] != "ready" {
			t.Fatalf("expected status 'ready', got '%s'", body["status"])
		}
	})

	t.Run("GET /api/v1/health", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var body struct {
			Success bool `json:"success"`
			Data    struct {
				Status             string `json:"status"`
				RegisteredServices int    `json:"registered_services"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if !body.Success || body.Data.Status != "healthy" {
			t.Fatalf("unexpected response: %+v", body)
		}
		if body.Data.RegisteredServices != 3 {
			t.Fatalf("expected 3 registered services, got %d", body.Data.RegisteredServices)
		}
	})
}
