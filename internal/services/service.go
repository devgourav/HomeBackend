package services

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
)

// Service defines the contract that every API service must satisfy.
type Service interface {
	// Name returns a human-readable identifier for the service.
	Name() string
	// Version returns the API version (e.g. "v1").
	Version() string
	// RegisterRoutes mounts all HTTP handlers onto the server mux.
	RegisterRoutes(mux *http.ServeMux)
}

// Lifecycle is an optional interface for services needing background startup/cleanup.
type Lifecycle interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// Registry manages all registered services on the webserver.
type Registry struct {
	services []Service
	logger   *slog.Logger
}

// NewRegistry initializes a new service registry.
func NewRegistry(logger *slog.Logger) *Registry {
	return &Registry{
		services: make([]Service, 0),
		logger:   logger,
	}
}

// Register adds one or more services to the registry.
func (r *Registry) Register(svcs ...Service) {
	for _, s := range svcs {
		r.services = append(r.services, s)
		r.logger.Info("registered service",
			slog.String("service", s.Name()),
			slog.String("version", s.Version()),
		)
	}
}

// MountAll registers HTTP routes for all services onto the given ServeMux.
func (r *Registry) MountAll(mux *http.ServeMux) {
	for _, s := range r.services {
		s.RegisterRoutes(mux)
	}
}

// StartAll invokes Start on any services implementing Lifecycle.
func (r *Registry) StartAll(ctx context.Context) error {
	for _, s := range r.services {
		if l, ok := s.(Lifecycle); ok {
			if err := l.Start(ctx); err != nil {
				return fmt.Errorf("failed to start service %s: %w", s.Name(), err)
			}
			r.logger.Info("started background lifecycle for service", slog.String("service", s.Name()))
		}
	}
	return nil
}

// StopAll invokes Stop on any services implementing Lifecycle.
func (r *Registry) StopAll(ctx context.Context) {
	for _, s := range r.services {
		if l, ok := s.(Lifecycle); ok {
			if err := l.Stop(ctx); err != nil {
				r.logger.Error("error stopping service",
					slog.String("service", s.Name()),
					slog.Any("error", err),
				)
			} else {
				r.logger.Info("stopped service lifecycle", slog.String("service", s.Name()))
			}
		}
	}
}

// Services returns the list of all registered services.
func (r *Registry) Services() []Service {
	return r.services
}
