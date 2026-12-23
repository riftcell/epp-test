.PHONY: lint-tool all test test-compat test-testcontainers test-testcontainers-local test-rri-conformance test-unit test-unit-rest test-simulator test-golden test-smoke fuzz test-integration vet fmt lint lint-fix govulncheck build tidy clean docker-build docker-run docker-test docker-selftest docker-mock-servers print-version print-image check-overview docker-release docker-push release verify-release lint-shell pre-push hooks mock-epp-server mock-rri-server size-check test-xsd

# The pinned lint-tool rule below precedes `all`; keep bare `make` running `all`.
.DEFAULT_GOAL := all

TC_DIR := testcontainers/eppmock

GOLANGCI_LINT_VERSION := v2.16.0
# GOVERSION can carry experiment suffixes such as "go1.26.12-X:nodwarf5"; a ':' in a target name breaks make.
GO_VERSION_TAG := $(subst :,_,$(firstword $(shell go env GOVERSION)))
LINT_BIN := $(CURDIR)/.bin/golangci-lint-$(GOLANGCI_LINT_VERSION)-$(GO_VERSION_TAG)
GOLANGCI_LINT := $(LINT_BIN)

$(LINT_BIN):
	mkdir -p .bin
	GOBIN="$(LINT_BIN).tmp" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(LINT_BIN).tmp/golangci-lint $(LINT_BIN)
	rm -rf $(LINT_BIN).tmp

lint-tool: $(LINT_BIN)

# Release version: the VERSION file is the single source of truth (also asserted by the eppmock module drift test).
RELEASE_VERSION := $(shell cat VERSION)
GIT_SHA := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
# Dev images claim the in-development release (the VERSION file) so eppmock options gated at that release pass.
DEV_BASE_VERSION := $(RELEASE_VERSION)
# Dev/CI builds are labelled <dev-base>-dev+<sha>; releases pass VERSION=<release> explicitly.
VERSION ?= $(DEV_BASE_VERSION)-dev+$(GIT_SHA)
IMAGE := riftcell/epp-mock

all: lint vet test-unit build

# Run untagged tests, including the eppmock module's offline unit tests (no Docker).
test:
	go test ./...
	cd $(TC_DIR) && go test -count=1 ./...

# Run the nested Testcontainers module tests against real Docker containers.
# Needs Docker; uses $EPPMOCK_IMAGE if set, else eppmock.DefaultImage (pulled from Docker Hub).
# Not in `all` because `all` must stay offline.
test-testcontainers:
	cd $(TC_DIR) && go test -tags docker -count=1 -v ./...

# Run the Testcontainers module tests against locally built images (labelled :dev and an unlabelled "old" image).
# The dev image claims 1.5.0 so options gated at 1.5.0 run instead of skipping; override with TC_DEV_VERSION.
TC_DEV_VERSION ?= 1.5.0-dev+$(GIT_SHA)
test-testcontainers-local: VERSION := $(TC_DEV_VERSION)
test-testcontainers-local: docker-mock-servers
	docker build --target mock-servers --build-arg VERSION= -t $(IMAGE):unlabelled .
	cd $(TC_DIR) && EPPMOCK_IMAGE=$(IMAGE):dev EPPMOCK_UNLABELLED_IMAGE=$(IMAGE):unlabelled go test -tags docker -count=1 -v ./...

# go-rriclient conformance against the stateful RRI mock: offline oracle suite plus the image-level pass
# (the image pass needs Docker and honours EPPMOCK_IMAGE; it skips when the image is older than 1.5.0).
test-rri-conformance:
	go test -tags unit -race -count=1 -run 'TestOracle|TestSurface' ./pkg/mock/rri/
	cd $(TC_DIR) && go test -tags docker -count=1 -run TestRRIConformanceImage ./...

# Run unit tests (mock-server-backed, offline).
# -race: detect data races early (mock servers use goroutines)
# -count=1: disable test result cache
test-unit:
	go test -tags unit -race -count=1 ./...

# Simulator packages: run by the CI simulator job (race) and excluded from test-unit-rest.
SIM_PKGS := ./internal/eppsim/... ./pkg/mock/epp/...

# Race-enabled run of the EPP simulator and in-process mock (CI simulator job, D-15).
test-simulator:
	go test -tags unit -race -count=1 $(SIM_PKGS)

# Golden suite: byte-stable responses and transcripts (stateless v1.2.2 bytes, stateful transcripts).
test-golden:
	go test -tags unit -count=1 -v -run 'Golden' ./internal/eppsim/

# v1.3 and v1.4 compatibility guards (DEBT-06, DEBT-10/11/12): frozen goldens plus compat tests.
test-compat:
	bash scripts/check-golden-v13.sh
	bash scripts/check-golden-v14.sh
	go test -tags unit -count=1 -run 'TestV13Compat|Golden|TestV14Compat|TestV15Compat|TestMetricsSeriesV14|TestBuildersV14' ./internal/eppsim/
	go test -tags unit -count=1 -run 'TestV15Compat' ./internal/eppsim/admin/
	go test -tags unit -count=1 -run 'CompatV14' ./cmd/mock-rri-server/ ./cmd/mock-epp-server/ ./pkg/mock/rri/
	go test -tags unit -count=1 -run 'TestXMLCorpusV14|TestClientFramesV14' ./pkg/epp/xml/ ./pkg/registrar/epp/

# XSD validation of golden transcripts, poll payloads and generated frames against the IETF core schemas (XSD-10).
test-xsd:
	go test -tags unit -count=1 -run 'TestGoldenTranscriptsValidate|TestPollPayloadsValidate|TestSweepGeneratedFramesValidate|TestProvenance' ./internal/eppxsd/ ./internal/eppsim/

# Unit tests outside the simulator packages (CI build-test; test-unit still runs everything).
test-unit-rest:
	go test -tags unit -race -count=1 $$(go list -tags unit ./... | grep -v -e '/internal/eppsim' -e '/pkg/mock/epp$$')

# Smoke test against a running mock (EPP_SMOKE_ADDR, EPP_SMOKE_MODE=stateful|stateless). Used by CI.
test-smoke:
	go test -tags smoke -count=1 -v ./internal/smoke/

# Run every fuzz target for FUZZTIME each (default 30s). Seed corpora already run under
# `make test-unit`; this is the longer on-demand session (D-17). Not part of `all` or CI.
# go test -fuzz accepts one target in one package per invocation, so each target is listed.
# Crashers are written to <pkg>/testdata/fuzz/<Target>/ — commit them as regression seeds.
FUZZTIME ?= 30s
fuzz:
	go test -tags unit -run='^$$' -fuzz='^FuzzReadFrameLimit$$' -fuzztime=$(FUZZTIME) ./pkg/epp/frame
	go test -tags unit -run='^$$' -fuzz='^FuzzReadRRIFrameLimit$$' -fuzztime=$(FUZZTIME) ./pkg/mock/rri
	go test -tags unit -run='^$$' -fuzz='^FuzzParse$$' -fuzztime=$(FUZZTIME) ./internal/eppsim/command
	go test -tags unit -run='^$$' -fuzz='^FuzzResponseBuilders$$' -fuzztime=$(FUZZTIME) ./internal/eppsim
	go test -tags unit -run='^$$' -fuzz='^FuzzCheckResponse$$' -fuzztime=$(FUZZTIME) ./internal/eppsim
	go test -tags unit -run='^$$' -fuzz='^FuzzBuild$$' -fuzztime=$(FUZZTIME) ./internal/eppsim/result
	go test -tags unit -run='^$$' -fuzz='^FuzzRewriteIdentity$$' -fuzztime=$(FUZZTIME) ./pkg/epp/record
	go test -tags unit -run='^$$' -fuzz='^FuzzRedact$$' -fuzztime=$(FUZZTIME) ./pkg/epp/record
	go test -tags unit -run='^$$' -fuzz='^FuzzPcapFrames$$' -fuzztime=$(FUZZTIME) ./pkg/epp/record
	go test -tags unit -run='^$$' -fuzz='^FuzzImportPcap$$' -fuzztime=$(FUZZTIME) ./pkg/epp/record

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
	go vet -tags smoke ./...
	cd $(TC_DIR) && go vet ./... && go vet -tags docker ./...

# Format all Go files, including those behind //go:build unit / integration tags.
# `lint` depends on this so formatting drift is corrected before linting runs.
fmt:
	go fmt ./...
	cd $(TC_DIR) && go fmt ./...

# Lint all packages in every build mode.
# Untagged lint skips tagged test files entirely (reporting a misleading "0 issues"),
# so unit and integration are linted explicitly — same gap `vet` closes above.
# The pinned linter is built by 'make lint-tool' into .bin/ with the current go; no GOTOOLCHAIN override is needed.
lint: fmt lint-shell lint-tool
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) run --build-tags=unit ./...
	$(GOLANGCI_LINT) run --build-tags=integration ./...
	$(GOLANGCI_LINT) run --build-tags=smoke ./...
	cd $(TC_DIR) && $(GOLANGCI_LINT) run ./... && $(GOLANGCI_LINT) run --build-tags=docker ./...

lint-fix: fmt lint-tool
	$(GOLANGCI_LINT) run --fix ./...
	$(GOLANGCI_LINT) run --build-tags=unit --fix ./...
	$(GOLANGCI_LINT) run --build-tags=integration --fix ./...
	$(GOLANGCI_LINT) run --build-tags=smoke --fix ./...
	cd $(TC_DIR) && $(GOLANGCI_LINT) run --fix ./... && $(GOLANGCI_LINT) run --build-tags=docker --fix ./...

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
	govulncheck -test -tags smoke ./...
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
	docker build --target conformance -t epp-test .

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
# Stamps VERSION (default <dev-base>-dev+<sha>) into the image label and --version.
docker-mock-servers:
	docker build --target mock-servers --build-arg VERSION=$(VERSION) -t $(IMAGE):latest -t $(IMAGE):dev .

# Print the version docker targets stamp into the image (CI reads this).
print-version:
	@echo $(VERSION)

# Print the Docker Hub repository (single source of IMAGE for scripts and workflows).
print-image:
	@echo $(IMAGE)

# Fail when docs/dockerhub.md has no paste marker or exceeds the Docker Hub overview size limit (REL-07). Offline.
check-overview:
	scripts/dockerhub-overview.sh check --repo $(IMAGE)

# Build the release image locally (manual publishing, D-16). Requires VERSION=<VERSION file> on the command line.
docker-release:
	@test "$(origin VERSION)" = "command line" || { echo "usage: make docker-release VERSION=$(RELEASE_VERSION)"; exit 1; }
	@test "$(VERSION)" = "$(RELEASE_VERSION)" || { echo "VERSION=$(VERSION) does not match the VERSION file ($(RELEASE_VERSION))"; exit 1; }
	docker build --target mock-servers --build-arg VERSION=$(VERSION) -t $(IMAGE):v$(VERSION) -t $(IMAGE):latest .
	test "$$(docker run --rm $(IMAGE):v$(VERSION) --version)" = "mock-epp-server $(VERSION)"
	test "$$(docker inspect -f '{{ index .Config.Labels "org.opencontainers.image.version" }}' $(IMAGE):v$(VERSION))" = "$(VERSION)"
	@echo "Built $(IMAGE):v$(VERSION) and $(IMAGE):latest. Publish with: make docker-push VERSION=$(VERSION) (see RELEASING.md)"

# Push the release image (manual, needs docker login). Never run from CI.
docker-push:
	@test "$(origin VERSION)" = "command line" || { echo "usage: make docker-push VERSION=$(RELEASE_VERSION)"; exit 1; }
	@test "$(VERSION)" = "$(RELEASE_VERSION)" || { echo "VERSION=$(VERSION) does not match the VERSION file ($(RELEASE_VERSION))"; exit 1; }
	docker push $(IMAGE):v$(VERSION)
	docker push $(IMAGE):latest

# Run the standalone mock EPP server (TLS, 127.0.0.1:7700) for manual integration testing.
# Change the listen address with -addr (make mock-epp-server ARGS="-addr 0.0.0.0:7700")
# or the EPP_MOCK_ADDR env var.
mock-epp-server:
	go run -ldflags "-X main.version=$(VERSION)" ./cmd/mock-epp-server $(ARGS)

# Run the standalone mock RRI server (TCP, 127.0.0.1:7701) for manual integration testing.
# Change the listen address with -addr (make mock-rri-server ARGS="-addr 0.0.0.0:7701")
# or the RRI_MOCK_ADDR env var.
mock-rri-server:
	go run ./cmd/mock-rri-server $(ARGS)

# Lint every scripts/*.sh with shellcheck (CI runs the same target). Uses a local shellcheck when
# installed, otherwise the pinned container image via docker or podman; fails when neither exists,
# so a missing tool can no longer hide script errors until CI.
SHELL_SCRIPTS := $(wildcard scripts/*.sh)
SHELLCHECK_IMAGE ?= docker.io/koalaman/shellcheck:v0.12.0
lint-shell:
	@if command -v shellcheck >/dev/null 2>&1; then \
		shellcheck $(SHELL_SCRIPTS); \
	elif rt=$$(command -v docker || command -v podman); then \
		echo "shellcheck not installed; using $(SHELLCHECK_IMAGE)"; \
		"$$rt" run --rm -v "$(CURDIR):/mnt:ro" -w /mnt $(SHELLCHECK_IMAGE) $(SHELL_SCRIPTS); \
	else \
		echo "lint-shell: install shellcheck (dnf install ShellCheck / apt install shellcheck) or docker/podman" >&2; exit 1; \
	fi

# Fast checks run by the pre-push hook (make hooks): shell lint and the Docker Hub overview limits.
# Fail when a release binary exceeds its byte cap in scripts/size-budget.txt (OBS-08). Offline once modules are downloaded.
size-check:
	bash scripts/size-check.sh

pre-push: lint-shell check-overview

# Opt-in: point git at .githooks so every push runs `make pre-push` first.
hooks:
	git config core.hooksPath .githooks
	@echo "pre-push hook enabled (bypass once with git push --no-verify)"

# Release from main: preflight, push the tag, follow the release.yml run. ARGS=--local runs the full local publish instead (see RELEASING.md). Preview: make release VERSION=X.Y.Z ARGS=--dry-run
release:
	@test "$(origin VERSION)" = "command line" || { echo "usage: make release VERSION=$(RELEASE_VERSION) [ARGS=\"--dry-run --local --yes\"]"; exit 1; }
	scripts/release.sh $(ARGS) $(VERSION)

# External check of a published release from a clean environment (REL-11). Run from a checkout of the released tag: make verify-release VERSION=1.4.0 [ARGS="--skip-overview"]
verify-release:
	@test "$(origin VERSION)" = "command line" || { echo "usage: make verify-release VERSION=$(RELEASE_VERSION) [ARGS=\"--skip-overview\"]"; exit 1; }
	scripts/verify-release.sh $(ARGS) $(VERSION)

# Remove generated binaries.
clean:
	rm -rf bin/
