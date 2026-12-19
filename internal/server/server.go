package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"home-backend/api"
	"home-backend/internal/config"
	"home-backend/internal/middleware"
	"home-backend/internal/services"
	"home-backend/pkg/response"
)

// Server coordinates HTTP routing, middleware, and lifecycle for all API services.
type Server struct {
	cfg      *config.Config
	logger   *slog.Logger
	registry *services.Registry
	httpSrv  *http.Server
	mux      *http.ServeMux
}

// New constructs a new Server instance.
func New(cfg *config.Config, logger *slog.Logger, registry *services.Registry) *Server {
	mux := http.NewServeMux()

	return &Server{
		cfg:      cfg,
		logger:   logger,
		registry: registry,
		mux:      mux,
	}
}

// SetupRoutes builds the routing tree and registers base root/discovery endpoints.
func (s *Server) SetupRoutes() http.Handler {
	// Root API index endpoint listing all services and endpoints
	s.mux.HandleFunc("GET /", s.handleRoot)
	s.mux.HandleFunc("GET /openapi.yaml", s.handleOpenAPI)
	s.mux.HandleFunc("GET /docs", s.handleDocs)

	// Mount all services from registry
	s.registry.MountAll(s.mux)

	// Build middleware chain (outermost to innermost)
	rateLimiter := middleware.NewRateLimiter(s.cfg.RateLimitRPS, s.cfg.RateLimitBurst)
	publicPaths := []string{"/healthz", "/readyz", "/docs", "/openapi.yaml"}

	handler := http.Handler(s.mux)
	handler = middleware.BearerAuth(s.cfg.APIKey, s.logger, publicPaths...)(handler)
	handler = rateLimiter.Middleware()(handler)
	handler = middleware.Logger(s.logger)(handler)
	handler = middleware.CORS(s.cfg.CORSAllowedOrigins)(handler)
	handler = middleware.SecurityHeaders(handler)
	handler = middleware.RequestID(handler)
	handler = middleware.Recoverer(s.logger)(handler)

	return handler
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		response.Error(w, http.StatusNotFound, "endpoint not found")
		return
	}

	svcs := s.registry.Services()
	svcSummaries := make([]map[string]string, 0, len(svcs))
	for _, svc := range svcs {
		svcSummaries = append(svcSummaries, map[string]string{
			"name":    svc.Name(),
			"version": svc.Version(),
		})
	}

	docs := make(map[string]string)
	for _, svc := range svcs {
		docs[svc.Name()] = fmt.Sprintf("/api/%s/%s", svc.Version(), svc.Name())
	}
	if _, ok := docs["health"]; ok {
		docs["health"] = "/api/v1/health, /healthz, /readyz"
	}
	if _, ok := docs["wealth-manager"]; ok {
		docs["wealth-manager"] = "/api/v1/wealth-manager/portfolio"
	}
	docs["openapi_spec"] = "/openapi.yaml"
	docs["api_reference"] = "/docs"

	response.Success(w, http.StatusOK, map[string]any{
		"server":   "home-backend",
		"status":   "running",
		"env":      s.cfg.Env,
		"services": svcSummaries,
		"docs":     docs,
	})
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(api.OpenAPIYAML)
}

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	html := `<!doctype html>
<html>
  <head>
    <title>home-backend API Reference</title>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
  </head>
  <body>
    <script id="api-reference" data-url="/openapi.yaml"></script>
    <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
  </body>
</html>`
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}

// Run starts the HTTP server and manages graceful shutdown.
func (s *Server) Run() error {
	if strings.TrimSpace(s.cfg.APIKey) == "" {
		return errors.New("API_KEY configuration is required")
	}

	handler := s.SetupRoutes()

	s.httpSrv = &http.Server{
		Addr:         s.cfg.Address(),
		Handler:      handler,
		ReadTimeout:  s.cfg.ReadTimeout,
		WriteTimeout: s.cfg.WriteTimeout,
		IdleTimeout:  s.cfg.IdleTimeout,
	}

	// Start background service lifecycles
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := s.registry.StartAll(ctx); err != nil {
		return fmt.Errorf("failed to start services: %w", err)
	}

	// Channel to catch interrupt signals
	shutdownCh := make(chan os.Signal, 1)
	signal.Notify(shutdownCh, os.Interrupt, syscall.SIGTERM)

	serverErrCh := make(chan error, 1)
	go func() {
		s.logger.Info("starting server",
			slog.String("address", s.cfg.Address()),
			slog.String("env", s.cfg.Env),
			slog.Int("services_count", len(s.registry.Services())),
		)

		if err := s.httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
	}()

	select {
	case err := <-serverErrCh:
		return fmt.Errorf("http server failed: %w", err)
	case sig := <-shutdownCh:
		s.logger.Info("received shutdown signal", slog.String("signal", sig.String()))
	}

	// Graceful shutdown with timeout
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer shutdownCancel()

	s.logger.Info("shutting down HTTP server...")
	if err := s.httpSrv.Shutdown(shutdownCtx); err != nil {
		s.logger.Error("server forced to shutdown", slog.Any("error", err))
	}

	// Stop background services
	s.logger.Info("stopping background services...")
	s.registry.StopAll(shutdownCtx)

	s.logger.Info("server shutdown complete")
	return nil
}
