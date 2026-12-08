# Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
# Copyright (C) 2026 Artemii Fedotov (n45037)
#
# This program is free software: you can redistribute it and/or modify
# it under the terms of the GNU Affero General Public License as published
# by the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# This program is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU Affero General Public License for more details.
#
# You should have received a copy of the GNU Affero General Public License
# along with this program.  If not, see <https://www.gnu.org/licenses/>.

SHELL := /bin/sh

GO ?= go
BINARY := bin/flock
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REVISION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
GOLANGCI_LINT_VERSION ?= v2.15.0
GOLANGCI_LINT ?= $(shell command -v golangci-lint 2>/dev/null || echo "$$($(GO) env GOPATH)/bin/golangci-lint")

.PHONY: all dev build docker-build test test-integration bench load-test lint check migrate seed backup restore sync-spec contract-check release-check tools clean

all: check

dev:
	$(GO) run ./cmd/flock serve

build:
	@mkdir -p $(dir $(BINARY))
	$(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BINARY) ./cmd/flock

docker-build:
	docker build --build-arg VERSION=$(VERSION) --build-arg REVISION=$(REVISION) -t huginn-flock:$(VERSION) .

test:
	$(GO) test ./...

test-integration:
	@test -n "$$TEST_DATABASE_URL" || { echo "TEST_DATABASE_URL is required" >&2; exit 1; }
	TEST_DATABASE_URL="$$TEST_DATABASE_URL" $(GO) test -count=1 ./internal/store ./internal/health ./internal/e2e

bench:
	@test -n "$$TEST_DATABASE_URL" || { echo "TEST_DATABASE_URL is required" >&2; exit 1; }
	TEST_DATABASE_URL="$$TEST_DATABASE_URL" $(GO) test -run '^$$' -bench . -benchmem ./internal/store

load-test:
	./scripts/load-test.sh $(URL)

lint:
	$(GO) vet ./...
	@test -x "$(GOLANGCI_LINT)" || { echo "golangci-lint not found; run make tools" >&2; exit 1; }
	"$(GOLANGCI_LINT)" run
	@for script in scripts/*.sh; do sh -n "$$script" || exit 1; done

check: lint test build

migrate:
	$(GO) run ./cmd/flock migrate

seed:
	./scripts/seed-dev.sh

backup:
	./scripts/backup.sh $(OUT)

restore:
	./scripts/restore.sh $(DUMP)

sync-spec:
	./scripts/sync-spec.sh

# Requires a huginn-protocol checkout beside this repository.
contract-check:
	node ../protocol/scripts/contract-check.mjs --spec spec

release-check:
	./scripts/release-check.sh

tools:
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

clean:
	rm -rf bin coverage.out
