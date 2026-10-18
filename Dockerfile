# Build stage
FROM golang:alpine AS builder

WORKDIR /app

# Download dependencies (if any added later)
COPY go.mod ./
RUN go mod download

# Copy source
COPY . .

# Compile optimized static binary
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -trimpath \
    -o /app/server ./cmd/server/main.go

# Production stage (Ultra-minimal Alpine image)
FROM alpine:latest

LABEL org.opencontainers.image.source="https://github.com/DevGouravRepos/HomeBackend"
LABEL org.opencontainers.image.description="Home Backend REST API"

RUN apk --no-cache add ca-certificates tzdata curl && \
    addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /home/appuser

COPY --from=builder /app/server ./server

USER appuser

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
  CMD curl -f http://localhost:8080/healthz || exit 1

ENTRYPOINT ["./server"]
