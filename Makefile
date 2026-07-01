.PHONY: help build run test test-cover lint tidy swagger docker-up docker-down loadtest

# Local Go toolchain lives in $HOME/goroot in this dev environment; adjust PATH
# if you installed Go elsewhere.
GO ?= go

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

build: ## Compile the server binary
	$(GO) build -o bin/server ./cmd/server

run: ## Run the server locally (needs MySQL + Redis reachable)
	$(GO) run ./cmd/server

test: ## Run all tests
	$(GO) test ./...

test-cover: ## Run tests with coverage and print the service-layer summary
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | grep -E 'internal/service|total:'

tidy: ## Sync go.mod/go.sum
	$(GO) mod tidy

swagger: ## Regenerate Swagger docs (requires: go install github.com/swaggo/swag/cmd/swag@latest)
	swag init -g cmd/server/main.go -o docs --parseDependency --parseInternal

docker-up: ## Start MySQL + Redis + app via docker compose
	docker compose up --build

docker-down: ## Stop and remove the docker compose stack
	docker compose down -v

loadtest: ## Run the feed load test (requires hey; server must be running)
	./scripts/loadtest.sh
