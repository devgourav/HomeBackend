.PHONY: all build run test race clean docker-build pb-schema help

APP_NAME ?= home-backend
BIN_DIR ?= bin
MAIN_PATH ?= cmd/server/main.go
REGISTRY ?= ghcr.io/devgouravrepos
IMAGE_TAG ?= latest

all: build

## help: Display available targets
help:
	@echo "Available commands:"
	@grep -h -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'

## run: Run the server directly using go run
run:
	go run $(MAIN_PATH)

## build: Build standard binary
build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/$(APP_NAME) $(MAIN_PATH)
	@echo "Built $(BIN_DIR)/$(APP_NAME)"

## build-prod: Build lightweight stripped binary with optimizations
build-prod:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -ldflags="-s -w" -trimpath -o $(BIN_DIR)/$(APP_NAME) $(MAIN_PATH)
	@echo "Built optimized production binary: $(BIN_DIR)/$(APP_NAME)"
	@ls -lh $(BIN_DIR)/$(APP_NAME)

## test: Run unit and integration tests
test:
	go test -v ./...

## pb-schema: Generate PocketBase collections JSON configuration from Go models
pb-schema:
	go run scripts/generate_pb_collections.go -out pocketbase_collections.json

## race: Run tests with race detection enabled
race:
	go test -race ./...

## vet: Run go vet linter
vet:
	go vet ./...

## clean: Remove build artifacts
clean:
	rm -rf $(BIN_DIR)
	@echo "Cleaned build artifacts"

## docker-build: Build minimal Docker image
docker-build:
	docker build -t $(APP_NAME):latest .

## docker-push: Build, tag, and push Docker image to GitHub Container Registry (ghcr.io)
docker-push: docker-build
	docker tag $(APP_NAME):latest $(REGISTRY)/$(APP_NAME):$(IMAGE_TAG)
	docker push $(REGISTRY)/$(APP_NAME):$(IMAGE_TAG)
