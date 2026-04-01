.PHONY: build test lint clean install fmt

BINARY_NAME=dingles
GO_CMD=go
GO_FILES=./...

build:
	$(GO_CMD) build -o $(BINARY_NAME) ./cmd/dingles

install: build
	install -m 755 $(BINARY_NAME) ~/.local/bin/$(BINARY_NAME)

test:
	$(GO_CMD) test -v -race ./...

test-cover:
	$(GO_CMD) test -v -race -coverprofile=coverage.out ./...
	$(GO_CMD) tool cover -html=coverage.out -o coverage.html

lint:
	$(GO_CMD) vet ./...
	@which golangci-lint > /dev/null || (echo "golangci-lint not installed, skipping..." && exit 0)
	golangci-lint run ./...

fmt:
	$(GO_CMD) fmt ./...

clean:
	rm -f $(BINARY_NAME)
	rm -f coverage.out coverage.html

deps:
	$(GO_CMD) mod download
	$(GO_CMD) mod tidy

all: deps fmt lint test build

help:
	@echo "Available targets:"
	@echo "  build       - Build the dingles binary"
	@echo "  install     - Install dingles to ~/.local/bin"
	@echo "  test        - Run tests"
	@echo "  test-cover  - Run tests with coverage report"
	@echo "  lint        - Run linters"
	@echo "  fmt         - Format code"
	@echo "  clean       - Clean build artifacts"
	@echo "  deps        - Download and tidy dependencies"
	@echo "  all         - Run all checks and build"
