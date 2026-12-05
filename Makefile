DB_HOST ?= localhost
DB_PORT ?= 5432
DB_USER ?= linko
DB_PASSWORD ?= linko
DB_NAME ?= linko
DATABASE_URL ?= postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable
MIGRATIONS_DIR ?= migrations
GOOSE ?= goose
BIN_DIR ?= bin
BINARY ?= $(BIN_DIR)/linko

.PHONY: build clean run test migrate-up migrate-down migrate-status migrate-create docker-up docker-reset-db

build:
	@mkdir -p $(BIN_DIR)
	go build \
		-ldflags "-X boot.dev/linko/internal/build.GitSHA=$$(git rev-parse HEAD) -X boot.dev/linko/internal/build.BuildTime=$$(date -u '+%Y-%m-%dT%H:%M:%SZ')" \
		-o $(BINARY) ./cmd/linko

clean:
	rm -rf $(BIN_DIR)

run: build
	./$(BINARY)

test:
	go test -race ./...

docker-up:
	docker compose up -d

docker-reset-db:
	docker compose rm -sfv postgres
	docker volume rm -f linko-starter_postgres_data || true
	docker compose up -d postgres

migrate-up:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" up

migrate-down:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" down

migrate-status:
	$(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" status

migrate-create:
	@if [ -z "$(NAME)" ]; then echo "Usage: make migrate-create NAME=migration_name"; exit 1; fi
	$(GOOSE) -dir $(MIGRATIONS_DIR) create $(NAME) sql
