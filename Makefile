.PHONY: all test test-testcontainers test-unit test-integration vet fmt lint lint-fix govulncheck build tidy clean docker-build docker-run docker-test docker-selftest docker-mock-servers mock-epp-server mock-rri-server

TC_DIR := testcontainers/eppmock

all: lint vet test-unit build

# Run untagged tests — validates the module compiles cleanly.
# No untagged test files exist yet; this target should exit 0 with "no test files".
test:
	go test ./...

# Run the nested Testcontainers module tests against real Docker containers.
# Needs Docker and pulls riftcell/epp-mock; not in `all` because `all` must stay offline.
test-testcontainers:
	cd $(TC_DIR) && go test -tags docker -count=1 -v ./...

# Run unit tests (mock-server-backed, offline).
# -race: detect data races early (mock servers use goroutines)
# -count=1: disable test result cache
test-unit:
	go test -tags unit -race -count=1 ./...

# Run integration tests for one registrar.
# Usage: make test-integration REGISTRAR=internetx
test-integration:
	go test -tags integration -run 'Test$(REGISTRAR)' -timeout 30m -v ./...

# Vet all packages in every build mode.
# Untagged vet skips tagged test files, so unit and integration are vetted
# explicitly — this type-checks integration tests without executing them.
vet:
	go vet ./...
	go vet -tags unit ./...
	go vet -tags integration ./...
	cd $(TC_DIR) && go vet ./... && go vet -tags docker ./...

# Format all Go files, including those behind //go:build unit / integration tags.
# `lint` depends on this so formatting drift is corrected before linting runs.
fmt:
	go fmt ./...
	cd $(TC_DIR) && go fmt ./...

# Lint all packages in every build mode. Requires golangci-lint in PATH.
# Untagged lint skips tagged test files entirely (reporting a misleading "0 issues"),
# so unit and integration are linted explicitly — same gap `vet` closes above.
# Install: curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b $(go env GOPATH)/bin v2.12.2
lint: fmt
	golangci-lint run ./...
	golangci-lint run --build-tags=unit ./...
	golangci-lint run --build-tags=integration ./...
	cd $(TC_DIR) && golangci-lint run ./... && golangci-lint run --build-tags=docker ./...

lint-fix: fmt
	golangci-lint run --fix ./...
	golangci-lint run --build-tags=unit --fix ./...
	golangci-lint run --build-tags=integration --fix ./...
	cd $(TC_DIR) && golangci-lint run --fix ./... && golangci-lint run --build-tags=docker --fix ./...

# Scan the module for known vulnerabilities. Requires govulncheck in PATH.
# govulncheck's -test flag defaults to false, so a bare scan skips every //go:build unit
# and //go:build integration test file — the same blind spot `vet` and `lint` close above.
# This is a test framework: the tagged test files are the product, so they are scanned too.
# Not wired into `all` — this target reaches vuln.go.dev over the network, and `all` must
# stay runnable offline.
# Install: go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck:
	govulncheck ./...
	govulncheck -test -tags unit ./...
	govulncheck -test -tags integration ./...
	cd $(TC_DIR) && govulncheck ./... && govulncheck -test -tags docker ./...

# Build all packages as a static binary (verifies CGO_ENABLED=0 constraint, INFRA-03).
build:
	CGO_ENABLED=0 go build -ldflags="-s -w" ./...

# Tidy go.mod and go.sum.
tidy:
	go mod tidy
	cd $(TC_DIR) && go mod tidy

# Build the Docker image (multi-stage: golang:1.26-alpine builder → scratch runtime).
# Produces a static conformance test binary with zero runtime dependencies (CICD-01).
docker-build:
	docker build -t epp-test .

# Run the conformance suite inside the Docker image.
# Expects no Go toolchain on the host — the binary is self-contained.
docker-run:
	docker run --rm epp-test

# Build and immediately run (convenience target for CI and local verification).
docker-test: docker-build docker-run

# Build and run the full unit suite (all packages) inside Docker.
# Uses the `selftest` stage which keeps the Go toolchain — image is larger (~300 MB)
# but runs `go test -tags unit ./...` across every package without needing Go on the host.
docker-selftest:
	docker build --target selftest -t epp-test-selftest .
	docker run --rm epp-test-selftest

# Build the standalone mock servers image (scratch, static binaries) used by the
# Docker Compose example in docs/how-to-integration-testing.md.
docker-mock-servers:
	docker build --target mock-servers -t riftcell/epp-mock:latest .

# Run the standalone mock EPP server (TLS, 127.0.0.1:7700) for manual integration testing.
# Change the listen address with -addr (make mock-epp-server ARGS="-addr 0.0.0.0:7700")
# or the EPP_MOCK_ADDR env var.
mock-epp-server:
	go run ./cmd/mock-epp-server $(ARGS)

# Run the standalone mock RRI server (TCP, 127.0.0.1:7701) for manual integration testing.
# Change the listen address with -addr (make mock-rri-server ARGS="-addr 0.0.0.0:7701")
# or the RRI_MOCK_ADDR env var.
mock-rri-server:
	go run ./cmd/mock-rri-server $(ARGS)

# Remove generated binaries.
clean:
	rm -rf bin/
