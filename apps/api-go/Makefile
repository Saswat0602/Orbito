.PHONY: all build clean dev test test-coverage parity-test lint fmt vet run tidy generate \
	db-generate db-migrate db-migrate-deploy db-migrate-down db-migrate-baseline db-status db-seed db-seed-admin \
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

# Database commands (goose SQL migrations embedded in orbitoctl + sqlc codegen)
db-generate: generate

db-migrate: ctl
	./$(BUILD_DIR)/$(CTL_NAME) db migrate up

db-migrate-deploy: ctl
	./$(BUILD_DIR)/$(CTL_NAME) db migrate up

db-migrate-down: ctl
	./$(BUILD_DIR)/$(CTL_NAME) db migrate down

db-migrate-baseline: ctl
	./$(BUILD_DIR)/$(CTL_NAME) db migrate baseline

db-status: ctl
	./$(BUILD_DIR)/$(CTL_NAME) db migrate status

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
	@echo "Refusing automatic destructive database reset. For local expand/contract rollback, run:"
	@echo "  ./apps/api-go/bin/orbitoctl db migrate down-to 20261106114254 && ./apps/api-go/bin/orbitoctl db migrate up"
	@exit 1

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
