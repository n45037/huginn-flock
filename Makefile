SHELL := /bin/sh

GO ?= go
BINARY := bin/flock
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOLANGCI_LINT_VERSION ?= v2.15.0
GOLANGCI_LINT ?= $(shell command -v golangci-lint 2>/dev/null || echo "$$($(GO) env GOPATH)/bin/golangci-lint")

.PHONY: all dev build test test-integration lint check migrate sync-spec tools clean

all: check

dev:
	$(GO) run ./cmd/flock serve

build:
	@mkdir -p $(dir $(BINARY))
	$(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BINARY) ./cmd/flock

test:
	$(GO) test ./...

test-integration:
	@test -n "$$TEST_DATABASE_URL" || { echo "TEST_DATABASE_URL is required" >&2; exit 1; }
	TEST_DATABASE_URL="$$TEST_DATABASE_URL" $(GO) test ./internal/store -run TestMigrate -v

lint:
	$(GO) vet ./...
	@test -x "$(GOLANGCI_LINT)" || { echo "golangci-lint not found; run make tools" >&2; exit 1; }
	"$(GOLANGCI_LINT)" run

check: lint test build

migrate:
	$(GO) run ./cmd/flock migrate

sync-spec:
	./scripts/sync-spec.sh

tools:
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

clean:
	rm -rf bin coverage.out
