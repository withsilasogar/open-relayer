.PHONY: build run-api run-worker run-cli migrate migrate-down docker-up docker-down test lint

# Build all binaries
build:
	go build -o bin/api ./cmd/api
	go build -o bin/worker ./cmd/worker
	go build -o bin/cli ./cmd/cli

# Run API server locally
run-api:
	go run ./cmd/api

# Run worker locally
run-worker:
	go run ./cmd/worker

# Run CLI
run-cli:
	go run ./cmd/cli $(ARGS)

# Run database migrations
migrate:
	migrate -path migrations -database "$(DATABASE_URL)" up

# Rollback last migration
migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1

# Create a new migration
migrate-create:
	migrate create -ext sql -dir migrations -seq $(NAME)

# Start docker services (postgres + redis only)
docker-up:
	docker compose up -d postgres redis

# Start all docker services
docker-up-all:
	docker compose up -d

# Stop docker services
docker-down:
	docker compose down

# Run tests
test:
	go test ./...

# Run linter
lint:
	golangci-lint run

# Download dependencies
deps:
	go mod tidy
	go mod download

# Generate a 32-byte encryption key
gen-key:
	@openssl rand -hex 32
