# Stage 1: builder — compile a static conformance test binary (CGO_ENABLED=0)
# Uses golang:1.26-alpine to match go.mod's declared go 1.26 minimum.
# Builder runs on the build host and cross-compiles for TARGETOS/TARGETARCH (multi-arch release builds avoid QEMU-emulated go builds).
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /build

# Copy dependency manifests first for layer caching.
COPY go.mod go.sum ./
RUN go mod download
RUN test -f /etc/ssl/certs/ca-certificates.crt || apk add --no-cache ca-certificates

# Copy the rest of the source tree.
COPY . .

# Compile the conformance test binary statically (no libc, no CGO).
# -tags unit: only the offline/mock test files are included.
# -c:         produce a test binary instead of running tests immediately.
# -o:         write the binary to a fixed path for the final stage to copy.
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go test -c -tags unit \
    -o /conformance.test \
    ./scenarios/conformance/

# Also compile the standalone mock servers as static binaries for the
# mock-servers stage below (used by the Docker Compose integration example).
# Release version stamped into mock-epp-server (--version, startup banner). Makefile passes it.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -ldflags="-s -w -X main.version=${VERSION}" \
    -o /mock-epp-server ./cmd/mock-epp-server && \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -ldflags="-s -w" \
    -o /mock-rri-server ./cmd/mock-rri-server
RUN mkdir -p /out/rec /out/runroot/run/epp-mock && chmod 1777 /out/runroot/run/epp-mock

# Stage 2: selftest — run the full unit suite (all packages) inside the container.
# Keeps the Go toolchain so `go test ./...` can run without a host Go installation.
# Used by `make docker-selftest`; not the production conformance image.
FROM golang:1.26-alpine AS selftest

WORKDIR /build
# Separate COPY so `go mod download` layer is cached when only source changes.
COPY go.mod go.sum ./
RUN go mod download
COPY . .

CMD ["go", "test", "-tags", "unit", "-count=1", "-v", "./..."]

# Stage 3: conformance — the conformance runner image. Build with `--target conformance`
# (Makefile docker-build does this). scratch means zero OS overhead, truly static binary.
# No shell, no libc, no Go toolchain at runtime (CICD-01 / INFRA-03).
FROM scratch AS conformance

COPY --from=builder /conformance.test /conformance.test

# Copy the YAML scenario files so the test binary can read them at runtime.
# The runner uses relative paths (e.g., "domain_lifecycle.yaml"), so the
# working directory must match the directory containing the YAML files.
COPY --from=builder /build/scenarios/conformance/*.yaml /scenarios/conformance/

# Set the working directory to the YAML scenario directory so os.ReadFile
# resolves relative scenario paths ("domain_lifecycle.yaml" → found).
WORKDIR /scenarios/conformance

# Run the test binary with verbose output by default.
ENTRYPOINT ["/conformance.test", "-test.v"]

# Stage 4: mock-servers (default target for `docker build .`, must stay last) — standalone mock EPP (TLS :7700) and RRI (:7701) servers.
# Also selectable with `--target mock-servers`. Defaults to the EPP server; override the
# entrypoint with /mock-rri-server for RRI. The listen address comes from the
# *_MOCK_ADDR env vars (0.0.0.0 here) so fault flags can be appended without -addr.
# The HEALTHCHECK auto-detects the running server and its address, so it also serves `--entrypoint /mock-rri-server` containers.
FROM scratch AS mock-servers

ARG VERSION=dev

LABEL org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/riftcell/epp-test" \
      org.opencontainers.image.description="Local mock EPP server (TLS, RFC 5730/5734) and DENIC RRI mock server for testing EPP clients in any language" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.title="epp-mock"

COPY --from=builder /mock-epp-server /mock-epp-server
COPY --from=builder /mock-rri-server /mock-rri-server
# writable-layer directory for --record via eppmock WithRecord; not a volume or tmpfs, so the file survives container stop and can be copied out.
COPY --from=builder /out/rec /var/lib/epp-mock/rec
# The running server records its listen address here (epp.addr / rri.addr) and the HEALTHCHECK reads it,
# so health works with any -addr, env var, --init or --user. Copied via its parent so the world-writable
# mode (for non-root users) is kept; COPY does not keep the mode of the source directory itself.
COPY --from=builder /out/runroot/ /
# CA roots for the recording proxy's verified upstream TLS (Phase 16 REC-03); crypto/x509 reads this path on Linux.
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

# Licences of vendored third-party schemas (InterNetX epp-schema-files, MIT) used by the internetx profile tests.
COPY --from=builder /build/third_party/internetx/LICENSE.md /build/third_party/internetx/PROVENANCE /licenses/internetx/

ENV EPP_MOCK_ADDR=0.0.0.0:7700 RRI_MOCK_ADDR=0.0.0.0:7701

EXPOSE 7700 7701
HEALTHCHECK --interval=5s --timeout=3s --start-period=2s --retries=3 \
  CMD ["/mock-epp-server", "healthcheck"]
ENTRYPOINT ["/mock-epp-server"]
