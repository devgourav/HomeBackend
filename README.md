# home-backend

Ultra-lightweight, high-performance Go webserver designed to host multiple API services within a unified, modular architecture.

Built with **Go 1.27.1** using modern Go standard library enhancements (`net/http.ServeMux` method & wildcard routing, `log/slog` structured logging, context propagation, and zero external framework bloat).

---

## Highlights

- **Ultra-Light & Blazing Fast**:
  - Zero external framework dependencies — pure Go standard library.
  - Sub-millisecond latency per request (< 100µs).
  - Minimal memory footprint (~8MB to 12MB RAM idle).
  - Fast static binary (< 7MB with `-ldflags="-s -w"`).
- **Multi-Service Architecture**:
  - Clean `services.Service` interface for mounting modular API services inside a single binary.
  - Pluggable `services.Registry` with automatic route mounting and optional background `Lifecycle` (`Start`/`Stop`) hooks.
  - Core service:
    - **Health Service**: `/healthz`, `/readyz`, `/api/v1/health` (liveness, readiness, uptime, runtime memory & goroutines).
- **Built-in Production Middleware**:
  - **Structured Logging (`slog`)**: High-speed contextual logging with request durations and status codes.
  - **Panic Recovery**: Catches unexpected panics with stack trace logging and returns structured 500 JSON.
  - **Request ID**: Context-propagated tracing (`X-Request-ID`).
  - **CORS**: Configurable cross-origin resource sharing with preflight support.
  - **Security Headers**: Standard OWASP headers (`nosniff`, `DENY`, etc.).
  - **Bearer API Key Auth**: Constant-time SHA-256 `Authorization: Bearer <API_KEY>` authentication with fail-fast startup validation.
  - **Token-Bucket Rate Limiter**: In-memory, per-IP rate limiting with automatic idle cleanup.
- **Graceful Shutdown**:
  - Handles `SIGINT` and `SIGTERM` signals, completing in-flight requests and stopping background service lifecycles.
- **Production Container Ready**:
  - Multi-stage minimal Alpine `Dockerfile` and `docker-compose.yml`.

---

## Project Structure

```
.
├── cmd/
│   └── server/
│       └── main.go              # Application entry point & service wiring
├── internal/
│   ├── config/                  # Environment variable configuration
│   ├── middleware/              # Request ID, slog, recoverer, CORS, rate limiter
│   ├── server/                  # HTTP Server coordinator & graceful shutdown
│   └── services/                # API Services & Service Registry
│       ├── service.go           # Service & Lifecycle interfaces, Registry
│       └── health/              # Health & readiness probes service
├── pkg/
│   └── response/                # Zero-alloc JSON response helpers
├── Dockerfile                   # Multi-stage minimal Dockerfile
├── docker-compose.yml           # Compose setup
├── Makefile                     # Build, run, test, and race detection commands
└── README.md
```

---

## Quick Start

### Prerequisites
- Go 1.22+ (configured with **Go 1.27.1**)

### 1. Run Server
Ensure `API_KEY` is set in `.env` or your environment (the server fails fast on startup if `API_KEY` is empty):

```bash
export API_KEY="$(openssl rand -hex 32)"
make run
```
Or directly:
```bash
go run cmd/server/main.go
```

The server starts on `http://0.0.0.0:8080`.

### 2. Run Tests
```bash
make test
```
To run with race detection:
```bash
make race
```

### 3. Build Optimized Production Binary
```bash
make build-prod
```
Creates a stripped, statically linked binary in `bin/home-backend`.

---

## Authentication

All endpoints require an `Authorization: Bearer <API_KEY>` header except `GET`/`HEAD` requests to `/healthz`, `/readyz`, `/docs`, and `/openapi.yaml` (plus CORS `OPTIONS` preflight requests).

Example:
```bash
curl -H "Authorization: Bearer $API_KEY" http://localhost:8080/api/v1/health
```

---

## API Endpoints

### Discovery & Root
| Method | Path | Description |
|---|---|---|
| `GET` | `/` | API service directory and server status |

### Health Service (`v1`)
| Method | Path | Description |
|---|---|---|
| `GET` | `/healthz` | Kubernetes/Docker liveness probe |
| `GET` | `/readyz` | Readiness probe |
| `GET` | `/api/v1/health` | Detailed health (uptime, memory alloc, goroutines, registered services) |

### Wealth Manager Service (`v1`)
| Method | Path | Description |
|---|---|---|
| `GET` | `/api/v1/wealth-manager/portfolio` | Retrieve comprehensive wealth portfolio bundle |
| `POST` | `/api/v1/wealth-manager/migrate` | Seed sample data into PocketBase collections |

### API Documentation & Specification
| Method | Path | Description |
|---|---|---|
| `GET` | `/openapi.yaml` | OpenAPI 3.1.0 specification (YAML) |
| `GET` | `/docs` | Interactive API documentation (Scalar UI) |

---

## How to Add a New API Service

To add any new service to the server:

### 1. Create your service package
Create `internal/services/myservice/service.go`:

```go
package myservice

import (
    "net/http"
    "home-backend/pkg/response"
)

type Service struct{}

func New() *Service {
    return &Service{}
}

func (s *Service) Name() string {
    return "myservice"
}

func (s *Service) Version() string {
    return "v1"
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
    mux.HandleFunc("GET /api/v1/myservice/hello", s.handleHello)
}

func (s *Service) handleHello(w http.ResponseWriter, r *http.Request) {
    response.Success(w, http.StatusOK, map[string]string{
        "greeting": "Hello from myservice!",
    })
}
```

### 2. Register in `cmd/server/main.go`
```go
mySvc := myservice.New()
registry.Register(mySvc)
```

The service is now mounted with full middleware, tracing, rate limiting, and discovery.

---

## Configuration Reference

Set via environment variables or `.env`:

| Variable | Default | Description |
|---|---|---|
| `SERVER_HOST` | `0.0.0.0` | Bind host address |
| `SERVER_PORT` / `PORT` | `8080` | Bind port number |
| `APP_ENV` | `development` | Environment (`development` or `production`) |
| `LOG_LEVEL` | `info` | Log level (`debug`, `info`, `warn`, `error`) |
| `SERVER_READ_TIMEOUT` | `10s` | Maximum duration for reading request |
| `SERVER_WRITE_TIMEOUT` | `15s` | Maximum duration for writing response |
| `SERVER_SHUTDOWN_TIMEOUT` | `10s` | Maximum duration to wait during graceful shutdown |
| `CORS_ALLOWED_ORIGINS` | `*` | Allowed CORS origins (comma-separated) |
| `API_KEY` | *(required)* | Static Bearer API key for endpoint authentication |
| `RATE_LIMIT_RPS` | `100` | Rate limiter tokens added per second per IP |
| `RATE_LIMIT_BURST` | `200` | Rate limiter maximum burst per IP |
| `POCKETBASE_URL` | `http://127.0.0.1:8090` | PocketBase database instance URL |
| `POCKETBASE_TOKEN` | `""` | Optional admin/user bearer authentication token |
| `POCKETBASE_TIMEOUT` | `5s` | PocketBase HTTP request timeout |

---

## Docker & Container Registry (GHCR)

### GitHub Actions CI/CD

The workflow in [.github/workflows/docker-publish.yml](.github/workflows/docker-publish.yml) runs on pushes/PRs to `main`, `v*.*.*` tags, and manual dispatch:

1. **Test & Build Check**: Runs `go vet ./...`, `go test -v -race ./...`, and verifies the static Linux production build.
2. **Docker Build & Auth Smoke Test**: Builds the container image, verifies fail-fast exit when `API_KEY` is missing, and verifies `/healthz` (`200`), unauthenticated `/api/v1/health` (`401`), and authenticated `/api/v1/health` (`200`) using `secrets.API_KEY`.
3. **Deploy Image to GHCR**: On `push` and `workflow_dispatch`, publishes multi-arch (`linux/amd64`, `linux/arm64`) images to `ghcr.io` (without embedding `API_KEY` in the image).

Configure `API_KEY` in your GitHub repository under **Settings -> Secrets and variables -> Actions -> New repository secret** before running the workflow.

### Build and Push Locally

```bash
# Build Docker image
make docker-build

# Push to GitHub Container Registry (ghcr.io)
make docker-push
```

Or with custom registry/tags:
```bash
make docker-push REGISTRY=ghcr.io/devgourav IMAGE_TAG=latest
```
