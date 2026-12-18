.PHONY: all build clean dev test test-coverage parity-test lint fmt vet run tidy generate \
	db-generate db-migrate db-migrate-deploy db-status db-seed db-seed-admin \
	db-seed-demo db-seed-clear db-seed-reset db-reset ctl

export GOTOOLCHAIN = local

APP_NAME = api
CTL_NAME = orbitoctl
BUILD_DIR = bin
CMD_DIR = cmd/api
CTL_DIR = cmd/orbitoctl

all: build

build:
	@mkdir -p $(BUILD_DIR)
	go build -ldflags="-w -s" -o $(BUILD_DIR)/$(APP_NAME) ./$(CMD_DIR)

ctl:
	@mkdir -p $(BUILD_DIR)
	go build -ldflags="-w -s" -o $(BUILD_DIR)/$(CTL_NAME) ./$(CTL_DIR)

generate:
	sqlc generate -f db/sqlc.yaml

# Database commands (interacting via standard Prisma migration authority)
db-generate: generate

db-migrate:
	@npm --prefix ../.. run db:migrate

db-migrate-deploy:
	@npm --prefix ../.. run db:migrate:deploy

db-status:
	@npm --prefix ../.. run prisma -- migrate status

db-seed:
	go run ./cmd/seed

db-seed-admin:
	go run ./cmd/seed -mode=admin

db-seed-demo:
	go run ./cmd/seed -mode=demo

db-seed-clear:
	go run ./cmd/seed -mode=clear

db-seed-reset: db-seed-clear db-seed

db-reset:
	@npm --prefix ../.. run db:reset

run:
	go run ./$(CMD_DIR)

AIR_BIN := $(shell command -v air 2>/dev/null || echo "$$(go env GOPATH)/bin/air")

dev:
	@if [ -x "$(AIR_BIN)" ]; then \
		"$(AIR_BIN)"; \
	else \
		echo "air not found; running without hot-reload (install: go install github.com/air-verse/air@latest)"; \
		go run ./$(CMD_DIR); \
	fi

test:
	go test -v -race ./...

parity-test:
	go test -v -race ./test/parity/...

test-coverage:
	@mkdir -p coverage
	go test -race -coverprofile=coverage/coverage.out ./...
	go tool cover -html=coverage/coverage.out -o coverage/coverage.html

lint:
	golangci-lint run ./...

fmt:
	gofmt -s -w .

vet:
	go vet ./...

clean:
	rm -rf $(BUILD_DIR) coverage

tidy:
	go mod tidy
