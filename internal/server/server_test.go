package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"home-backend/internal/config"
	"home-backend/internal/pocketbase"
	"home-backend/internal/server"
	"home-backend/internal/services"
	"home-backend/internal/services/health"
	"home-backend/internal/services/wealthmanager"
)

const testAPIKey = "test-api-key-12345"

func setupTestServer() http.Handler {
	cfg := &config.Config{
		Host:               "127.0.0.1",
		Port:               "8080",
		Env:                "test",
		LogLevel:           slog.LevelDebug,
		CORSAllowedOrigins: []string{"*"},
		RateLimitRPS:       100,
		RateLimitBurst:     100,
		APIKey:             testAPIKey,
		PocketBaseURL:      "http://127.0.0.1:8090",
		PocketBaseTimeout:  1 * time.Second,
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	registry := services.NewRegistry(logger)

	pbClient := pocketbase.NewClient(cfg.PocketBaseURL, cfg.PocketBaseToken, cfg.PocketBaseTimeout)

	registry.Register(
		health.New(func() int { return len(registry.Services()) }),
		wealthmanager.NewWithPocketBase(pbClient),
	)

	srv := server.New(cfg, logger, registry)
	return srv.SetupRoutes()
}

func TestServerRoutingAndMiddleware(t *testing.T) {
	handler := setupTestServer()

	t.Run("GET / Root Discovery requires auth", func(t *testing.T) {
		unauthReq := httptest.NewRequest(http.MethodGet, "/", nil)
		unauthRec := httptest.NewRecorder()
		handler.ServeHTTP(unauthRec, unauthReq)
		if unauthRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without auth, got %d", unauthRec.Code)
		}

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+testAPIKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}

		// Verify security headers
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("missing nosniff header")
		}
		if rec.Header().Get("X-Request-ID") == "" {
			t.Errorf("missing X-Request-ID header")
		}

		var res struct {
			Success bool `json:"success"`
			Data    struct {
				Server   string              `json:"server"`
				Services []map[string]string `json:"services"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if res.Data.Server != "home-backend" {
			t.Errorf("unexpected server name: %s", res.Data.Server)
		}
		if len(res.Data.Services) != 2 {
			t.Errorf("expected 2 services, got %d", len(res.Data.Services))
		}
	})

	t.Run("CORS preflight OPTIONS request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/wealth-manager/portfolio", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected 204 for OPTIONS, got %d", rec.Code)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("unexpected allow origin: %s", rec.Header().Get("Access-Control-Allow-Origin"))
		}
	})

	t.Run("GET /api/v1/health requires auth", func(t *testing.T) {
		unauthReq := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
		unauthRec := httptest.NewRecorder()
		handler.ServeHTTP(unauthRec, unauthReq)
		if unauthRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without auth, got %d", unauthRec.Code)
		}

		req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
		req.Header.Set("Authorization", "Bearer "+testAPIKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("GET /healthz and /readyz are public", func(t *testing.T) {
		for _, path := range []string{"/healthz", "/readyz"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200 for %s without auth, got %d", path, rec.Code)
			}
		}
	})

	t.Run("GET /openapi.yaml", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/yaml; charset=utf-8" {
			t.Errorf("expected application/yaml content-type, got %s", ct)
		}
		if len(rec.Body.Bytes()) == 0 {
			t.Errorf("expected non-empty OpenAPI spec")
		}
	})

	t.Run("GET /docs", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/docs", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("expected text/html content-type, got %s", ct)
		}
	})

	t.Run("GET non-existent route requires auth then returns 404 JSON", func(t *testing.T) {
		unauthReq := httptest.NewRequest(http.MethodGet, "/non-existent", nil)
		unauthRec := httptest.NewRecorder()
		handler.ServeHTTP(unauthRec, unauthReq)
		if unauthRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without auth, got %d", unauthRec.Code)
		}

		req := httptest.NewRequest(http.MethodGet, "/non-existent", nil)
		req.Header.Set("Authorization", "Bearer "+testAPIKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
	})

	t.Run("GET /api/v1/wealth-manager/portfolio rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/wealth-manager/portfolio", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
		if rec.Header().Get("X-Request-ID") == "" {
			t.Errorf("expected X-Request-ID on 401 response")
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("expected security headers on 401 response")
		}
	})
}

func TestServerRunFailsWithoutAPIKey(t *testing.T) {
	cfg := &config.Config{
		Host: "127.0.0.1",
		Port: "0",
		Env:  "development",
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	registry := services.NewRegistry(logger)
	srv := server.New(cfg, logger, registry)

	if err := srv.Run(); err == nil {
		t.Fatal("expected Run() to fail when APIKey is empty")
	}
}
