# epp-test

[![CI](https://github.com/riftcell/epp-test/actions/workflows/ci.yml/badge.svg)](https://github.com/riftcell/epp-test/actions/workflows/ci.yml)

**A local EPP test server (mock EPP server / EPP sandbox) and DENIC RRI mock for clients in any language, plus a Go conformance test framework.**

## Try it in 30 seconds

```sh
# Start the mock EPP server (TLS) on 127.0.0.1:7700
docker run --rm -p 7700:7700 riftcell/epp-mock
```

In another terminal, peek at the greeting with nothing but `openssl` (`tail -c +5` strips the 4-byte EPP length header):

```sh
(sleep 2) | timeout 4 openssl s_client -connect 127.0.0.1:7700 -quiet 2>/dev/null | tail -c +5
```

```xml
<?xml version="1.0" encoding="UTF-8" standalone="no"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><greeting><svID>Mock EPP Server</svID><svDate>2026-12-09T10:17:53Z</svDate>…</svcMenu></greeting></epp>
```

Or run a complete session (greeting, login, domain:check, logout) with the bundled PHP client:

```sh
php docs/examples/php/epp.php
```

```
greeting: ok
login: 1000
check: 1000 avail=1
logout: 1500
```

The server's TLS certificate is self-signed and regenerated on every start, so your client must skip certificate verification in tests.

## Why

Few open-source EPP test servers exist, so EPP client developers usually test against a registry sandbox, if they can get one. This mock EPP server lets you check offline, locally and in CI that your client gets the 4-byte length framing right (the length includes the header), completes the TLS handshake and the greeting/login/command/logout flow, and survives faults: login failures, delays, disconnects and malformed frames. It works with any language that can open a socket: PHP (for example metaregistrar/php-epp-client), Node, Python, Java, Rust and Go. A DENIC RRI mock server (plain TCP) ships in the same image.

The mock is stateless and always succeeds: info commands return no `resData` and polling is not supported. See [What the mock returns](docs/how-to-docker-mock.md#what-the-mock-returns) before relying on it for response parsing.

## Run the Mock Server with Docker

```sh
# EPP over TLS on 127.0.0.1:7700
docker run --rm -p 7700:7700 riftcell/epp-mock:latest

# DENIC RRI over plain TCP on 127.0.0.1:7701
docker run --rm -p 7701:7701 --entrypoint /mock-rri-server riftcell/epp-mock:latest

# Fault injection: just append flags, no -addr needed
docker run --rm -p 7700:7700 riftcell/epp-mock:latest --login-mode=always
```

The listen address comes from an environment variable, so flags never change it:

| Variable | Image default | Bare binary default |
| -------- | ------------- | ------------------- |
| `EPP_MOCK_ADDR` | `0.0.0.0:7700` | `127.0.0.1:7700` |
| `RRI_MOCK_ADDR` | `0.0.0.0:7701` | `127.0.0.1:7701` |
| `EPP_MOCK_MAX_FRAME` | `1048576` | `1048576` |
| `RRI_MOCK_MAX_FRAME` | `65536` | `65536` |

An explicit `-addr` / `-max-frame` flag overrides its variable. See [How-To: Docker Mock](docs/how-to-docker-mock.md) for wire framing, TLS settings and what the mock returns. Ready-to-run PHP clients are in [`docs/examples/php/`](docs/examples/php/).

### Use in GitHub Actions

Run the mock as service containers; the job reaches them on `localhost`:

```yaml
jobs:
  epp-client-tests:
    runs-on: ubuntu-latest
    services:
      epp-mock:
        image: riftcell/epp-mock:latest
        ports: ["7700:7700"]
      rri-mock:
        image: riftcell/epp-mock:latest
        ports: ["7701:7701"]
        options: --entrypoint /mock-rri-server
    steps:
      - uses: actions/checkout@v4
      - name: Wait for the mock servers
        run: |
          timeout 30 bash -c 'until (echo > /dev/tcp/127.0.0.1/7700) 2>/dev/null; do sleep 1; done'
          timeout 30 bash -c 'until (echo > /dev/tcp/127.0.0.1/7701) 2>/dev/null; do sleep 1; done'
      - name: Run client tests
        env: {EPP_HOST: 127.0.0.1, EPP_PORT: "7700", RRI_HOST: 127.0.0.1, RRI_PORT: "7701"}
        run: <your test command>
```

GitHub `services:` has no `command` or `entrypoint` keys, so `options: --entrypoint /mock-rri-server` selects the RRI server. The image has no health check, so the wait step is required. See [How-To: Docker Mock](docs/how-to-docker-mock.md#github-actions) for GitLab CI and details.

### Use from Go tests with Testcontainers

```sh
go get github.com/riftcell/epp-test/testcontainers/eppmock
```

```go
func TestMyClient(t *testing.T) {
    ctx := context.Background()
    epp, err := eppmock.RunEPP(ctx, eppmock.WithArgs("--response-delay=100ms"))
    if err != nil { t.Fatal(err) }
    testcontainers.CleanupContainer(t, epp)
    addr, err := epp.Addr(ctx) // "host:port", TLS, self-signed cert
    if err != nil { t.Fatal(err) }
    // point your client at addr
}
```

`eppmock.RunRRI` has the same API for the DENIC RRI server (plain TCP). The helper lives in a nested Go module with its own `go.mod`, so the root module has no Docker dependencies. Its releases are tagged `testcontainers/eppmock/vX.Y.Z`; the first is `testcontainers/eppmock/v0.1.0`.

## Test your own Go client

If your client is written in Go, run it against the in-process mock server inside `go test`, with no Docker. The complete, compiling example is [`examples/goclient/client_test.go`](examples/goclient/client_test.go). It is built under the `unit` tag, so `go test -tags unit ./...` keeps it from rotting. Implementing the full `registrar.Registrar` interface also lets you run the YAML conformance scenarios.

```go
// Implement the sub-interfaces you need. Implement the full registrar.Registrar
// to run the YAML conformance scenarios via pkg/runner.
var _ registrar.DomainChecker = (*myClient)(nil)

// dial() and the CheckDomain body (domain:check XML over a framed TLS
// connection) are in the full file.
func (c *myClient) CheckDomain(ctx context.Context, names ...string) ([]registrar.DomainResult, error)

func TestMyClientCheckDomain(t *testing.T) {
	srv := epp_mock.NewMockEPPServer(t)
	clientCert, err := epp_mock.GenerateClientCert(srv.CAKey, srv.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      srv.ClientPool,
		ServerName:   "127.0.0.1",
		MinVersion:   tls.VersionTLS12,
	}

	// The in-process mock does not auto-greet: queue the greeting, then the reply.
	srv.InjectPoll(greetingXML)
	srv.Expect <- checkRespXML

	c, err := dial(context.Background(), srv.Addr(), tlsCfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.conn.Close() }) // lets the mock handler exit promptly

	results, err := c.CheckDomain(context.Background(), "example.com")
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.NotNil(t, results[0].Available)
	assert.True(t, *results[0].Available)

	select {
	case frame := <-srv.Received:
		assert.Contains(t, string(frame), "<domain:check")
		assert.Contains(t, string(frame), "example.com")
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for the frame received by the mock")
	}
}
```

## Registrar adapters

Adapters for InternetX, NiCAT and EURid (EPP) and DENIC (RRI) are included and verified against the in-process mocks. Verification against real OT&E/sandbox environments is pending; see [docs/TODO.md](docs/TODO.md).

## Quick Start (Go framework)

```sh
# 1. Clone the repository (or add as a Go module dependency)
git clone https://github.com/riftcell/epp-test && cd epp-test

# 2. Copy the example config (unit tests need no real credentials)
cp configs/epp-test.example.yaml epp-test.yaml

# 3. Run the unit test suite
go test -tags unit ./...
```

## Documentation

| Guide | Description |
| ----- | ----------- |
| [Getting Started](docs/getting-started.md) | Install, configure, and run your first test in under 10 minutes |
| [How-To: Docker Mock](docs/how-to-docker-mock.md) | Test a client in any language (e.g. PHP) against the `riftcell/epp-mock` image |
| [How-To: Domains](docs/how-to-domains.md) | Domain lifecycle: check, create, info, update, renew, transfer, delete |
| [How-To: Contacts](docs/how-to-contacts.md) | Contact lifecycle: create, info, update, delete, domain association |
| [How-To: Hosts](docs/how-to-hosts.md) | Host lifecycle: create subordinate nameserver, info, update glue, delete |
| [How-To: Polling](docs/how-to-polling.md) | EPP message queue: trigger, wait, assert content, ack, verify empty |
| [How-To: DENIC RRI](docs/how-to-denic-rri.md) | DENIC-specific RRI operations: TRANSIT, AUTHINFO1/AUTHINFO2, info, delete |
| [Config Reference](docs/config-reference.md) | Every `RegistrarConfig` field with env var, type, default, and validation |
| [Architecture](docs/architecture.md) | 4-layer diagram and how to add a new registrar |
| [Go client example](examples/goclient/client_test.go) | Compiling `DomainChecker` adapter tested against the in-process mock |
| [Conventions](CONVENTIONS.md) | Go coding conventions for this project |
| [Security](SECURITY.md) | Security policy and vulnerability reporting |
| [How-To: Integration Testing](docs/how-to-integration-testing.md) | Three-tier testing strategy: in-process, standalone mock server, and real OT&E |
| [License](LICENSE) | MIT license terms for this project |
| [Contributors](CONTRIBUTORS) | People who have contributed to this project |

## Test Modes

| Command | What runs |
| ------- | --------- |
| `go test ./...` | Compile-time assertions only (no network, no mock servers) |
| `go test -tags unit ./...` | Full unit suite using in-process mock servers (offline, fast) |
| `make mock-epp-server` / `make mock-rri-server` | Long-running mock server in a separate process for manual integration testing |
| `docker run -p 7700:7700 riftcell/epp-mock:latest` | Same mock server from Docker, for clients in any language (see [Docker Mock](docs/how-to-docker-mock.md)) |
| `go test -tags integration ./...` | Integration suite against OT&E endpoints (requires credentials) |

See [How-To: Integration Testing](docs/how-to-integration-testing.md) for a detailed walkthrough of all three tiers, including Docker Compose examples.

## Continuous Integration

Every push and pull request to `main` runs the CI workflow defined in [`.github/workflows/ci.yml`](.github/workflows/ci.yml). Each CI step has a local equivalent so a red build can be reproduced without reading the YAML:

| CI step | Local command |
| ------- | ------------- |
| Build | `make build` |
| Vet | `make vet` |
| Compile check | `make test` |
| Unit tests | `make test-unit` |
| Lint | `make lint` |
| Vulnerability scan | `make govulncheck` |
| Testcontainers module tests | `make test-testcontainers` |
| Mock image services smoke test | see [docs/how-to-docker-mock.md#github-actions](docs/how-to-docker-mock.md#github-actions) (`docker run` equivalents) |

CI runs the offline `unit`-tagged suite against in-process mock servers, plus two Docker jobs: a smoke test of the published `riftcell/epp-mock` image as GitHub Actions service containers, and the Testcontainers module tests. Integration tests (`make test-integration`, `./run-integration.sh`) are **not** run in CI because they need OT&E credentials and network access to registrar sandboxes; run them locally or in a separate credentialed pipeline.

Unit test reports (`junit.xml`, `report.json`, `report.txt`, `report.html`) are uploaded as the `unit-test-reports` artifact on every run, including failures.

## Module Path

```
github.com/riftcell/epp-test
```

Requires Go 1.26.11 or later.
