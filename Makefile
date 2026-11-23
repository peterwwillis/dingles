.PHONY: build test test-unit test-unit-offline test-integration test-e2e test-cover test-cover-unit test-cover-integration test-cover-e2e cover-check lint clean install fmt docker-build release release-check release-plan bump publish hooks

BINARY_NAME=dingles
VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo "dev")

# The gate: formatting, static analysis, all three test layers with skip
# detection, and the binary build — all inside the pinned image. See
# scripts/gate.sh. `test` still runs the layers without the skip enforcement,
# for a quick loop during development.
build:
	@VERSION="$(VERSION)" scripts/gate.sh

install: build
	install -m 755 $(BINARY_NAME) ~/.local/bin/$(BINARY_NAME)

test: test-unit test-integration test-e2e

# The unit layer runs in the git-enabled image on purpose. The offline image has
# no git, and every git-backed test in internal/store and internal/git skips
# itself when git is missing, so `make build` used to report success without ever
# running them (38 skips, including a regression test for a data-loss bug).
# `test-unit-offline` keeps the no-network path alive; it is a smoke check, not
# the gate.
test-unit:
	scripts/docker-test-git ./internal/... ./cmd/...

test-unit-offline:
	scripts/docker-test ./internal/... ./cmd/...

test-integration:
	scripts/docker-test ./integration/...

test-e2e:
	scripts/docker-test-git ./e2e/...

# Coverage, measured per layer and merged. `go test -coverprofile` inside the
# container used to disappear with its working directory, and it never passed
# -coverpkg, so a profile either did not exist or under-reported. The e2e layer
# runs an instrumented CLI (see scripts/cover.sh) because the suite execs the
# binary as a subprocess, which a test-process profile cannot see.
test-cover:
	scripts/cover.sh all

test-cover-unit:
	scripts/cover.sh unit

test-cover-integration:
	scripts/cover.sh integration

test-cover-e2e:
	scripts/cover.sh e2e

# The floor the project defends for unit coverage of internal/ (COVERAGE_FLOOR,
# default 70). A change that drops it fails here instead of being noticed later.
cover-check:
	scripts/cover.sh check

docker-build:
	docker build --build-arg VERSION=$(VERSION) -t $(BINARY_NAME) .

# One command that ships a release: audit, cut, gate, build, publish, verify.
# Converges and is safe to re-run; see scripts/publish.sh --help.
publish:
	scripts/publish.sh

release: publish

release-check:
	@scripts/publish.sh --check

release-plan:
	@scripts/publish.sh --plan

bump:
	scripts/bump.sh

hooks:
	scripts/install-hooks.sh

lint:
	go vet ./...
	@if command -v golangci-lint > /dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed, skipping..."; \
	fi

fmt:
	go fmt ./...

clean:
	rm -f $(BINARY_NAME)
	rm -f coverage.out coverage.html

deps:
	go mod download
	go mod tidy

all: deps fmt lint test build

help:
	@echo "Available targets:"
	@echo "  build            - Build the dingles binary"
	@echo "  install          - Install dingles to ~/.local/bin"
	@echo "  test             - Run all tests in Docker (unit + integration + e2e)"
	@echo "  test-unit        - Run unit tests in Docker, with git (nothing skips)"
	@echo "  test-unit-offline - Run unit tests without network or git (git-backed tests skip)"
	@echo "  test-integration - Run integration tests in Docker"
	@echo "  test-e2e         - Run E2E tests in Docker"
	@echo "  test-cover       - Merge unit + integration + e2e coverage (coverage.out/html)"
	@echo "  test-cover-unit  - Unit-layer coverage only"
	@echo "  test-cover-integration - Integration-layer coverage only"
	@echo "  test-cover-e2e   - E2E coverage from the instrumented CLI (GOCOVERDIR)"
	@echo "  cover-check      - Fail when unit coverage of internal/ drops below COVERAGE_FLOOR (70)"
	@echo "  docker-build     - Build Docker image (also runs all tests)"
	@echo "  publish          - Cut, gate, build and publish everything pending (scripts/publish.sh)"
	@echo "  release          - Alias for publish"
	@echo "  release-plan     - Show what publish would do, change nothing"
	@echo "  release-check    - Exit 1 if a release is pending or the tags drift"
	@echo "  bump             - Only cut the version (changelog, commit, tag)"
	@echo "  hooks            - Install the commit-msg and pre-push hooks"
	@echo "  lint             - Run linters"
	@echo "  fmt              - Format code"
	@echo "  clean            - Clean build artifacts"
	@echo "  deps             - Download and tidy dependencies"
	@echo "  all              - Run all checks and build"
