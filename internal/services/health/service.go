package health

import (
	"net/http"
	"runtime"
	"time"

	"home-backend/pkg/response"
)

// Service provides health check and probe endpoints.
type Service struct {
	startTime      time.Time
	serviceCountFn func() int
}

// New creates a new Health service.
func New(serviceCountFn func() int) *Service {
	return &Service{
		startTime:      time.Now(),
		serviceCountFn: serviceCountFn,
	}
}

func (s *Service) Name() string {
	return "health"
}

func (s *Service) Version() string {
	return "v1"
}

// RegisterRoutes registers the health and probe endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", s.handleLiveness)
	mux.HandleFunc("GET /readyz", s.handleReadiness)
	mux.HandleFunc("GET /api/v1/health", s.handleDetailedHealth)
}

func (s *Service) handleLiveness(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, http.StatusOK, map[string]string{
		"status": "up",
	})
}

func (s *Service) handleReadiness(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, http.StatusOK, map[string]string{
		"status": "ready",
	})
}

func (s *Service) handleDetailedHealth(w http.ResponseWriter, r *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	svcCount := 0
	if s.serviceCountFn != nil {
		svcCount = s.serviceCountFn()
	}

	response.Success(w, http.StatusOK, map[string]any{
		"status":             "healthy",
		"uptime_seconds":     time.Since(s.startTime).Seconds(),
		"registered_services": svcCount,
		"go_version":         runtime.Version(),
		"goroutines":         runtime.NumGoroutine(),
		"memory_alloc_mb":    float64(m.Alloc) / 1024 / 1024,
		"memory_total_mb":    float64(m.TotalAlloc) / 1024 / 1024,
		"memory_sys_mb":      float64(m.Sys) / 1024 / 1024,
	})
}
