package main

import (
	"log/slog"
	"os"
	"strings"

	"home-backend/internal/config"
	"home-backend/internal/pocketbase"
	"home-backend/internal/server"
	"home-backend/internal/services"
	"home-backend/internal/services/health"
	"home-backend/internal/services/wealthmanager"
)

func main() {
	// 1. Load configuration
	cfg := config.Load()

	// 2. Initialize structured logging (Text for dev, JSON for prod)
	var logHandler slog.Handler
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.IsProduction() {
		logHandler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		logHandler = slog.NewTextHandler(os.Stdout, opts)
	}
	logger := slog.New(logHandler)
	slog.SetDefault(logger)

	if strings.TrimSpace(cfg.APIKey) == "" {
		logger.Error("API_KEY is required to start the server")
		os.Exit(1)
	}

	// 3. Initialize PocketBase Database Client with automatic authentication
	pbClient := pocketbase.NewClient(cfg.PocketBaseURL, cfg.PocketBaseToken, cfg.PocketBaseTimeout)
	if cfg.PocketBaseAuthIdentity != "" && cfg.PocketBaseAuthPassword != "" {
		pbClient.SetAuthCredentials(cfg.PocketBaseAuthCollection, cfg.PocketBaseAuthIdentity, cfg.PocketBaseAuthPassword)
		logger.Info("configured pocketbase automatic authentication",
			slog.String("identity", cfg.PocketBaseAuthIdentity),
			slog.String("collection", cfg.PocketBaseAuthCollection),
		)
	}

	// 4. Initialize Service Registry
	registry := services.NewRegistry(logger)

	// 5. Instantiate API Services
	healthSvc := health.New(func() int {
		return len(registry.Services())
	})
	wealthManagerSvc := wealthmanager.NewWithPocketBase(pbClient)

	// 6. Register API Services
	registry.Register(
		healthSvc,
		wealthManagerSvc,
	)

	// 7. Build and Run Server
	srv := server.New(cfg, logger, registry)
	if err := srv.Run(); err != nil {
		logger.Error("server exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
