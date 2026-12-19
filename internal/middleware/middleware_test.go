package middleware_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"home-backend/internal/middleware"
)

func TestRequestIDMiddleware(t *testing.T) {
	handler := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := middleware.GetRequestID(r.Context())
		if reqID == "" {
			t.Error("expected request ID in context, got empty")
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	respReqID := rec.Header().Get(middleware.RequestIDHeader)
	if respReqID == "" {
		t.Error("expected X-Request-ID header in response")
	}
}

func TestRecovererMiddleware(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	panicHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("simulated fatal error")
	})

	handler := middleware.Recoverer(logger)(panicHandler)

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rec := httptest.NewRecorder()

	// Should not crash the test process
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 status code on panic, got %d", rec.Code)
	}
}

func TestRateLimiter(t *testing.T) {
	// RPS = 1, Burst = 2
	rl := middleware.NewRateLimiter(1, 2)
	handler := rl.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1st request - should pass
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req1.RemoteAddr = "192.168.1.100:12345"
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 1st request to pass, got %d", rec1.Code)
	}

	// 2nd request - should pass (burst = 2)
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.RemoteAddr = "192.168.1.100:12345"
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 2nd request to pass, got %d", rec2.Code)
	}

	// 3rd request immediately - should be rate limited (429)
	req3 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req3.RemoteAddr = "192.168.1.100:12345"
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 3rd request to be 429, got %d", rec3.Code)
	}

	// Different IP should still pass
	req4 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req4.RemoteAddr = "192.168.1.200:12345"
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("expected different IP to pass, got %d", rec4.Code)
	}
}

func TestCORS(t *testing.T) {
	cors := middleware.CORS([]string{"http://example.com"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "http://example.com")
	rec := httptest.NewRecorder()
	cors.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("expected 204 for OPTIONS, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://example.com" {
		t.Errorf("expected allowed origin http://example.com, got %s", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestBearerAuth(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	t.Run("enforces bearer auth and public path exemptions", func(t *testing.T) {
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
		handler := middleware.BearerAuth("super-secret-key", logger, "/healthz", "/docs")(okHandler)

		tests := []struct {
			name       string
			method     string
			path       string
			authHeader string
			wantStatus int
		}{
			{name: "public GET /healthz", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK},
			{name: "public HEAD /docs", method: http.MethodHead, path: "/docs", wantStatus: http.StatusOK},
			{name: "POST to public path rejected without token", method: http.MethodPost, path: "/healthz", wantStatus: http.StatusUnauthorized},
			{name: "missing header", method: http.MethodGet, path: "/api/v1/health", wantStatus: http.StatusUnauthorized},
			{name: "wrong scheme", method: http.MethodGet, path: "/api/v1/health", authHeader: "Basic dXNlcjpwYXNz", wantStatus: http.StatusUnauthorized},
			{name: "empty bearer token", method: http.MethodGet, path: "/api/v1/health", authHeader: "Bearer   ", wantStatus: http.StatusUnauthorized},
			{name: "invalid token", method: http.MethodGet, path: "/api/v1/health", authHeader: "Bearer wrong-key", wantStatus: http.StatusUnauthorized},
			{name: "valid token", method: http.MethodGet, path: "/api/v1/health", authHeader: "Bearer super-secret-key", wantStatus: http.StatusOK},
			{name: "case-insensitive bearer scheme", method: http.MethodPost, path: "/api/v1/items", authHeader: "bearer   super-secret-key  ", wantStatus: http.StatusOK},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(tc.method, tc.path, nil)
				if tc.authHeader != "" {
					req.Header.Set("Authorization", tc.authHeader)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)

				if rec.Code != tc.wantStatus {
					t.Fatalf("got status %d, want %d", rec.Code, tc.wantStatus)
				}

				if tc.wantStatus == http.StatusUnauthorized {
					if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="home-backend"` {
						t.Errorf("unexpected WWW-Authenticate header: %q", got)
					}
					var body struct {
						Success bool   `json:"success"`
						Error   string `json:"error"`
					}
					if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
						t.Fatalf("failed to parse 401 JSON: %v", err)
					}
					if body.Success || body.Error != "unauthorized" {
						t.Errorf("unexpected 401 body: %+v", body)
					}
				}
			})
		}

		if !strings.Contains(logBuf.String(), "unauthorized api request") {
			t.Errorf("expected warn log on unauthorized request, got %q", logBuf.String())
		}
		if strings.Contains(logBuf.String(), "wrong-key") || strings.Contains(logBuf.String(), "super-secret-key") {
			t.Errorf("logs must never contain token values")
		}
	})

	t.Run("fails closed when configured key is empty", func(t *testing.T) {
		handler := middleware.BearerAuth("", nil, "/healthz")(okHandler)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
		req.Header.Set("Authorization", "Bearer anything")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 when apiKey is empty, got %d", rec.Code)
		}

		pubReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		pubRec := httptest.NewRecorder()
		handler.ServeHTTP(pubRec, pubReq)

		if pubRec.Code != http.StatusOK {
			t.Fatalf("expected public /healthz to remain 200, got %d", pubRec.Code)
		}
	})
}
