# How-To: Test Any EPP/RRI Client Against the Docker Mock

You don't need Go to use the mock servers. The `riftcell/epp-mock` image contains the standalone mock EPP and DENIC RRI servers as static binaries, so a client written in PHP, Python, Java or any other language can test against it.

The mock checks that your client frames messages correctly, completes the TLS handshake and handles the session flow (greeting, login, commands, logout). It also handles [fault injection](how-to-fault-injection.md). By default it behaves as a stateful in-memory registry (sessions, domains, contacts, hosts, poll queue); a legacy stateless mode always succeeds. See [What the mock returns](#what-the-mock-returns).

## Start the Servers

```sh
# EPP over TLS on port 7700
docker run --rm -p 7700:7700 riftcell/epp-mock:latest

# DENIC RRI over plain TCP on port 7701
docker run --rm -p 7701:7701 --entrypoint /mock-rri-server riftcell/epp-mock:latest
```

Your client connects to `127.0.0.1:7700` (EPP) or `127.0.0.1:7701` (RRI). Use any username and password: the mock accepts all credentials unless you start it with `--auth strict`. Each server logs the commands it receives to stderr, so `docker logs` shows what your client sent.

Use a tag such as `v1.5.0` instead of `latest` to pin a version. Since v1.3.0 `latest` is stateful; add `--mode=stateless` (or `EPP_MOCK_MODE=stateless`) for the v1.2.x always-succeeds behaviour. To build the image from source, run `make docker-mock-servers`.

### Passing Flags

Append flags directly after the image name:

```sh
# Reject every login with code 2200
docker run --rm -p 7700:7700 riftcell/epp-mock:latest --login-mode=always
```

The listen address comes from `EPP_MOCK_ADDR` / `RRI_MOCK_ADDR` (image defaults `0.0.0.0:7700` / `0.0.0.0:7701`), so flags never change it. An explicit `-addr` still overrides the variable. Inbound frames are size-limited: `-max-frame` (or `EPP_MOCK_MAX_FRAME` / `RRI_MOCK_MAX_FRAME`) sets the maximum payload in bytes, defaulting to 1048576 for EPP and 65536 for RRI. A frame whose header announces a larger payload, or an invalid length (EPP header below 4, RRI header 0), is logged and the connection is closed; other connections are unaffected. RFC 5734 permits closing the connection on protocol errors. An invalid environment value makes the server exit at startup. 

**Limits and input guards.** Commands are recognised by namespace URI, so clients using `d:` or the default namespace work like `domain:`. A frame containing a DOCTYPE, a processing instruction (other than the leading XML declaration) or nesting deeper than 64 gets result 2001 "Command syntax error" and the connection stays open. A check with more than `-max-check-names` targets (default 100) gets 2306 "Parameter value policy error", also keeping the connection open. Connections beyond `-max-sessions` (default 256) are logged and closed before the greeting. A connection is closed when no complete frame arrives within `-idle-timeout` (default 5m, `0` disables); active sessions are never cut off, which replaces the fixed 5-minute connection lifetime of v1.2.2. `-max-objects` (default 100000) caps domains + contacts + hosts per registry; creates beyond it get 2400. `-max-queue` (default 10000) caps messages per poll queue; new messages are dropped and logged when full. Malformed-XML responses are unchanged from v1.2.2. Each limit also has an `EPP_MOCK_*` variable (see the Docker Hub page); a flag overrides it. These limits are EPP-only.

See [Fault Injection](how-to-fault-injection.md) for all flags; replace `go run ./cmd/mock-epp-server` with the `docker run` prefix above.

### Modes: stateful (default) and stateless

Since v1.3 the EPP server is stateful by default: it runs a session state machine, so commands before login get `2002` and error cases return RFC 5730 result codes. To get the v1.2.2 always-succeeds responses back, byte for byte, pass `--mode=stateless` or set `EPP_MOCK_MODE=stateless`. The second startup log line shows the active mode.

```sh
# Legacy v1.2.2 behaviour
docker run --rm -p 7700:7700 riftcell/epp-mock:latest --mode=stateless

# Accept only configured logins (placeholder credentials)
docker run --rm -p 7700:7700 -e EPP_MOCK_AUTH_USERS=registrar-a:change-me \
  riftcell/epp-mock:latest --auth strict
```

With `--auth strict` only configured clID/password pairs can log in; others get `2200`. See [config reference](config-reference.md#session-and-auth) for the users file.

**Strict services.** Without `--strict-services` (or `EPP_MOCK_STRICT_SERVICES=true`) the objURIs and extURIs declared at login are only logged. With it, an objURI not offered in the greeting, or any extURI (the greeting offers no extensions), gets `2307` at login. After login, a command in an undeclared object namespace gets `2307` and one using an undeclared extension gets `2103`.

### Registry state, clock and reproducible runs

Seven settings control the stateful registry. `--state-scope` (`EPP_MOCK_STATE_SCOPE`) is `global` (all connections share one registry, the default), `registrar` (one isolated registry per login ID) or `connection` (a fresh registry per connection). `--clock-start` (`EPP_MOCK_CLOCK_START`) is an RFC 3339 instant for the virtual clock; unset means real time at startup. `--rand-seed` (`EPP_MOCK_RAND_SEED`) seeds generated values such as authInfo; unset means a random seed that is logged so you can reproduce the run. `--delete-grace` (`EPP_MOCK_DELETE_GRACE`) is a duration such as `24h`: with `0` (the default) a domain delete is immediate, with a positive value the domain stays in `pendingDelete` and the delete answers 1001 until the virtual clock passes the grace period.
 `--clock` (`EPP_MOCK_CLOCK`) is `frozen` (the default) or `running`, where the virtual clock follows real time from `--clock-start`. `--transfer-window` (`EPP_MOCK_TRANSFER_WINDOW`) is the time after which a pending domain transfer is auto-approved on the virtual clock (default `15s`, `0` disables). `--poll-piggyback` (`EPP_MOCK_POLL_PIGGYBACK`) adds `<msgQ count id/>` to every response after login while the poll queue is non-empty.

```bash
docker run --rm -p 7700:7700 riftcell/epp-mock:latest --state-scope=registrar --clock-start=2026-01-15T10:00:00Z --rand-seed=42 --delete-grace=24h
```

`--lifecycle-defaults` (`EPP_MOCK_LIFECYCLE_DEFAULTS`) applies the lifecycle default set of a built-in `--profile`, for example `--profile=internetx --lifecycle-defaults`; it needs image 1.5.0 or later. The nine duration flags (`--add-grace`, `--renew-grace`, `--autorenew-grace`, `--transfer-grace`, `--transfer-lock`, `--delete-grace`, `--rgp-redemption`, `--rgp-pending-delete`, `--rgp-pending-restore`) accept `none` to disable a window. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

To let transfers auto-approve in real time and see queue counts on every response:

```bash
docker run --rm -p 7700:7700 riftcell/epp-mock:latest --clock=running --transfer-window=30s --poll-piggyback
```

Use `registrar` scope for parallel CI jobs that share one container, each with its own login ID. See [config-reference.md](config-reference.md#registry-state-fixtures-replay-record-and-admin).

### Admin listener in Docker

The admin API (reset, clock control, state dump) is off by default. Inside a container it must listen on `0.0.0.0`, and a non-loopback bind fails startup unless a token is set:

```bash
docker run --rm -p 7700:7700 -p 8700:8700 \
  -e EPP_MOCK_ADMIN_ADDR=0.0.0.0:8700 -e EPP_MOCK_ADMIN_TOKEN=$TOKEN \
  -v ./seed.yaml:/seed.yaml:ro -e EPP_MOCK_SEED=/seed.yaml \
  riftcell/epp-mock:latest

curl -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8700/reset
```

`GET /healthz` needs no token and works as a container healthcheck, for example `curl -fs http://127.0.0.1:8700/healthz`. Publish port 8700 only to trusted networks. See [how-to-seed-and-reset.md](how-to-seed-and-reset.md) for the seed schema and the full API.

### Docker Compose

When your client runs in another container, it reaches the mock by service name. Set `EPP_MOCK_SAN` (or pass `-san`) with that name so the server's certificate matches the hostname:

```yaml
services:
  mock-epp:
    image: riftcell/epp-mock:latest
    environment:
      EPP_MOCK_SAN: mock-epp

  mock-rri:
    image: riftcell/epp-mock:latest
    entrypoint: ["/mock-rri-server"]

  client-tests:
    image: your-client-under-test   # e.g. your PHP test image running phpunit
    depends_on: [mock-epp, mock-rri]
    environment:
      EPP_HOST: mock-epp
      EPP_PORT: "7700"
      RRI_HOST: mock-rri
      RRI_PORT: "7701"
```

These environment variables are read by your own client code, as in the PHP examples below; the mock itself ignores them.

### GitHub Actions

Run both mocks as service containers. The job runs on the runner host, so `localhost` works:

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

The same services block runs in [`.github/workflows/services-smoke.yml`](../.github/workflows/services-smoke.yml) (manual dispatch with an image input), which checks both containers are healthy before its steps, reads the EPP greeting and performs an RRI login and logout.

Notes:

- GitHub `services:` has no `command` or `entrypoint` keys. `options:` is passed verbatim to `docker create`, so `--entrypoint /mock-rri-server` selects the RRI server. (`--network` is the documented unsupported option.)
- Because no command arguments can be passed, fault flags cannot be used in `services:` (set `EPP_MOCK_SAN` in the service `env:` for certificate names). For fault flags, start the mock in a step: `docker run -d -p 7700:7700 riftcell/epp-mock:latest --login-mode=always`.
- From v1.5.0 the image carries a `HEALTHCHECK` (see [Container health](#container-health)), and GitHub waits for a service container's health status before the steps start, for the RRI service as well (the check finds the running server by itself). The wait step above stays useful for older images.
- Do not add `--health-cmd` to `options:`. Docker runs it through `/bin/sh`, the image is built from `scratch` and has no shell, so the container never becomes healthy (verified: every attempt fails with `exec: "/bin/sh": stat /bin/sh: no such file or directory`). Rely on the image `HEALTHCHECK`; only its timing can be changed, with `--health-interval`, `--health-timeout`, `--health-retries` and `--health-start-period`.
- The certificate is signed by a CA the server generates at every start, so a client that does not fetch that CA must skip verification, as the PHP examples do (see [Verifying the certificate](#verifying-the-certificate)). No `-san` is needed on `localhost`. If the job itself uses `container:`, reach the services by service name (`epp-mock`, `rri-mock`) instead.
- The `docker-mock-services` job in [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs exactly this block and the PHP examples against it.

### Container health

**Problem.** CI needs a container health status it can wait for, for the EPP and the RRI server alike. The image is built from `scratch` and has no shell, so a shell-based health command cannot run.

**Switch on.** Always on in the image since v1.5.0; nothing to enable.

- Flag: the `healthcheck` subcommand (`mock-epp-server healthcheck -addr host:port`, `-target`, `-timeout`); it is a subcommand, not a server flag.
- Env var: `EPP_MOCK_ADDR` and `RRI_MOCK_ADDR` tell the check where to probe.
- Go option: n/a (the in-process mock needs no health check).
- eppmock option: n/a (the container wait is built in).
- Profile-file key: n/a.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed; the probe works in every mode and with every profile.

**Request and response.** The probe sends and reads no EPP data. The image `HEALTHCHECK` runs it every 5 seconds (timeout 3s, start period 2s, 3 retries):

```bash
/mock-epp-server healthcheck
```

It auto-detects which server runs: first a TLS handshake on the EPP address, then, if that fails, a plain TCP connect to the RRI address. It exits 0 when one of them answers, 1 when none does, and 2 for bad flags. The same command works for `--entrypoint /mock-rri-server` containers, so no health override is needed for RRI.

| Flag | Default | Meaning |
|------|---------|---------|
| `-target auto\|epp\|rri` | `auto` | Probe only one kind of server |
| `-addr host:port` | see below | Probe this address instead; a wildcard host such as `0.0.0.0` is dialed as `127.0.0.1` |
| `-timeout 3s` | `3s` | Timeout per probe |

You do not need to configure the check. When the server starts listening, it writes the address it bound to `/run/epp-mock/epp.addr` (or `rri.addr`) inside the container, and the check reads that file. So the container stays healthy however you set the port: with `-addr`, with `EPP_MOCK_ADDR` / `RRI_MOCK_ADDR`, behind `docker run --init` or a wrapper script, or as a non-root `--user`:

```bash
docker run -d riftcell/epp-mock:latest -addr 0.0.0.0:7800
```

Where the port comes from, first match wins:

1. The check's own `-addr host:port`.
2. The address the running server wrote to `/run/epp-mock`.
3. `EPP_MOCK_ADDR` and `RRI_MOCK_ADDR`. The image sets them to `0.0.0.0:7700` and `0.0.0.0:7701`.
4. The defaults `127.0.0.1:7700` and `127.0.0.1:7701`.

Step 2 is skipped only when the server cannot write the file, for example with `docker run --read-only`; the server logs a warning at startup. Then set the matching env var instead of `-addr`, mount a writable `/run/epp-mock` (`--tmpfs /run/epp-mock`), or override the check with `healthcheck -addr host:port`. Outside the image the directory does not exist and the server writes nothing. If you override the check, use the exec form, because the image has no shell; in Docker Compose that is a `CMD` list:

```yaml
services:
  epp:
    image: riftcell/epp-mock:latest
    healthcheck:
      test: ["CMD", "/mock-epp-server", "healthcheck"]
      interval: 2s
      timeout: 3s
      retries: 10
```

Properties of the probe:

- It sends and reads no EPP data and does not wait for the greeting. `connect_delay` starts after the TLS handshake, so a probe is never delayed by it.
- It does not need the admin API.
- It is not counted in the metrics, the recording or the fault sequence numbers. With a very low `--max-sessions` a probe can still be refused.
- It needs no client certificate and does not verify the server certificate.

**Poll message.** None.

**Source and confidence.** Client feedback and the CI usability requests (INFRA-07). Ledger rules: none, this is container plumbing and not registry behaviour. Confidence: documented, checked in CI by the `docker-mock-services` job. Sample: `TestHealthcheckNotDelayed` in [`examples/ci/infra_test.go`](../examples/ci/infra_test.go).

Check the health of a running container with `docker inspect -f '{{.State.Health.Status}}' <container>`, or run the command by hand with `docker exec <container> /mock-epp-server healthcheck`. Forms that go through a shell, such as `docker run --health-cmd`, do not work on this image. The sample runs the probe against a server with `connect_delay: 2s`.

### Inline fault and seed settings from env alone

**Problem.** A `services:` entry or a plain `docker run` cannot mount files, so the registry seed and the fault profile have to arrive through the environment.

**Switch on.** Two settings take their content directly:

- Flag: `--seed-yaml` (the registry seed, same schema as a [seed file](how-to-seed-and-reset.md#seed-files); exclusive with `--seed`) and `--fault-profile-yaml` (the whole fault profile, see [Inline fault YAML](how-to-fault-injection.md#9-inline-fault-yaml)).
- Env var: `EPP_MOCK_SEED_YAML` and `EPP_MOCK_FAULT_PROFILE_YAML`.
- Go option: `epp.WithSeedYAML(data)` in `pkg/mock/epp` for the seed; for faults use `epp.WithFaultProfile(p)`.
- eppmock option: `eppmock.WithSeedYAML(yaml)` and `eppmock.WithFaultProfileYAML(yaml)` (image 1.5.0 or newer).
- Profile-file key: n/a (a profile file is a file).

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed.

**Request and response.** No wire exchange; the seed is loaded at startup.

A value is inline YAML when it contains `:`, a newline, `{` or a space; any other value is decoded as base64 (padded or unpadded). Encode a file with `base64 -w0 seed.yaml`. A seed of this shape:

```yaml
contacts:
  - id: con1
    clID: reg-a
    postalInfo:
      - type: int
        name: Max Mustermann
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: a.example
    clID: reg-a
    registrant: con1
```

is accepted inline or encoded. In a GitHub Actions `services:` entry pass it inline as a multi-line value:

```yaml
services:
  epp-mock:
    image: riftcell/epp-mock:latest
    ports: ["7700:7700"]
    env:
      EPP_MOCK_SEED_YAML: |
        contacts:
          - id: con1
            clID: reg-a
            postalInfo:
              - type: int
                name: Max Mustermann
                addr:
                  city: Berlin
                  cc: DE
            email: max@example.com
        domains:
          - name: a.example
            clID: reg-a
            registrant: con1
```

With `docker run` encode the file:

```bash
docker run --rm -p 7700:7700 -e EPP_MOCK_SEED_YAML="$(base64 -w0 seed.yaml)" riftcell/epp-mock:latest
```

An invalid inline value exits 2 at startup.

**Poll message.** None.

**Source and confidence.** Client feedback and the CI usability requests (INFRA-08). Ledger rules: none, this is configuration plumbing. Confidence: documented. Samples: `TestSeedYAMLInlineOrBase64` and `TestServicesSeedYAML` in [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) parse the seed above inline, base64-encoded and inside the `services:` entry.

### Verifying the certificate

**Problem.** The generated certificate is signed by a CA that changes at every start, so clients skip verification. They should be able to verify it instead.

**Switch on.** Get the CA, or bring your own certificate:

- Flag: `-ca-file` (write the CA PEM to a path), `-tls-cert` and `-tls-key` (use your own pair; both are required together).
- Env var: `EPP_MOCK_CA_FILE`, `EPP_MOCK_TLS_CERT`, `EPP_MOCK_TLS_KEY`, `EPP_MOCK_SAN` for extra certificate names.
- Go option: `epp.WithAdmin(token)` in `pkg/mock/epp` starts the admin listener; the in-process mock already exposes its test CA as `CACert` and `ClientPool`.
- eppmock option: `eppmock.WithTLSFiles(certPath, keyPath)` and `eppmock.WithSAN(...)`; `eppmock.WithAdmin()` serves `/ca.pem`.
- Profile-file key: n/a.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed.

**Request and response.** A verified TLS handshake for `localhost`; no EPP frames are involved. By default the server creates a CA and a leaf certificate signed by it at every start; the leaf is not a CA itself. The leaf is valid for `localhost`, `127.0.0.1`, `::1`, the container hostname and every name given with `-san` / `EPP_MOCK_SAN`. A client can verify it once it trusts the CA, which it can get in two ways:

- `GET /ca.pem` on the admin listener (needs the admin API and its bearer token):

  ```bash
  docker run -d -p 7700:7700 -p 8700:8700 -e EPP_MOCK_ADMIN_ADDR=0.0.0.0:8700 -e EPP_MOCK_ADMIN_TOKEN=$TOKEN riftcell/epp-mock:latest
  curl -fs -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8700/ca.pem -o ca.pem
  ```

- `EPP_MOCK_CA_FILE` (`-ca-file`): the server writes the CA PEM (mode 0644) to that path at startup, for example on a mounted volume.

To use your own certificate, set `EPP_MOCK_TLS_CERT` and `EPP_MOCK_TLS_KEY` (`-tls-cert` / `-tls-key`) to PEM files. Both must be given, otherwise startup exits 2. With a fixed pair there is no generated CA: `GET /ca.pem` answers 404, `-ca-file` and `-san` only log a warning, and your clients trust whatever signed your certificate.

The startup log prints the SHA-256 fingerprint of the generated CA.

**Poll message.** None.

**Source and confidence.** Client feedback and the CI usability requests (INFRA-09). Ledger rules: none, this is TLS plumbing. Confidence: documented. Sample: `TestVerifiedTLS` in [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) fetches the CA through the admin client, completes a verified handshake for `localhost` and loads a fixed pair with `tls.LoadX509KeyPair`.

### GitLab CI

```yaml
epp-client-tests:
  image: php:8.3-cli   # your client's image
  services:
    - name: riftcell/epp-mock:latest
      alias: epp-mock
      variables: {EPP_MOCK_SAN: epp-mock}
    - name: riftcell/epp-mock:latest
      alias: rri-mock
      entrypoint: ["/mock-rri-server"]
  variables: {EPP_HOST: epp-mock, EPP_PORT: "7700", RRI_HOST: rri-mock, RRI_PORT: "7701"}
  script:
    - <your test command>
```

GitLab services support `entrypoint`, `command` and `alias`; the job reaches each service by its alias.

## Go: Testcontainers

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

`eppmock.RunRRI` has the same API for the DENIC RRI server (plain TCP). The helper lives in a nested Go module with its own `go.mod`, so the root module has no Docker dependencies. Its releases are tagged `testcontainers/eppmock/vX.Y.Z`; the current release is `testcontainers/eppmock/v0.4.0`, which defaults to `riftcell/epp-mock:v1.5.0`.

Options available with any image (v0.1.0): `WithImage`, `WithArgs` (fault-injection flags), `WithSAN` (EPP only) and `WithStartupTimeout`. Options that need image v1.3.0 or newer: `WithMode`, `WithProfile`, `WithSeed`, `WithFixtures`, `WithReplay`, `WithReplayStrict`, `WithClockStart`, `WithStateScope`, `WithAdmin` and `WithAdminToken`; `Reset` and `AdminAddr` work after `WithAdmin`. An older image fails with `ErrImageTooOld`. See [How-To: Testcontainers](how-to-testcontainers.md) for every option. Tests that use it should be gated by a build tag of your choice and skip when Docker is unavailable (`testcontainers.SkipIfProviderIsNotHealthy(t)`).

## Wire Protocol Essentials

Both protocols put a 4-byte big-endian length header before each message, but **the header counts different things**. Getting this wrong is the most common bug.

| | EPP (port 7700) | RRI (port 7701) |
|---|---|---|
| Transport | TLS 1.2+ (no client certificate required) | Plain TCP |
| Length header | 4 bytes, big-endian, **includes the 4 header bytes** (RFC 5734) | 4 bytes, big-endian, **body only** |
| Body | EPP XML (RFC 5730) | `key: value` lines separated by `\n` |
| Who speaks first | Server sends `<greeting>` on connect | Client sends `LOGIN` |
| Logout | Server answers `1500` and closes the connection | Server answers `RESULT: success` and closes the connection |

Example: a 100-byte XML body is sent as EPP header `00 00 00 68` (104). The same 100-byte body in RRI is sent with header `00 00 00 64` (100).

### TLS

The EPP mock creates a new CA and a certificate signed by it every time it starts, so you can't pin or trust it in advance unless you fetch the CA (see [Verifying the certificate](#verifying-the-certificate)). Without the CA, disable verification in test configuration only. In PHP:

```php
$ctx = stream_context_create(['ssl' => [
    'verify_peer'      => false,
    'verify_peer_name' => false,
]]);
```

The certificate is valid for `localhost`, `127.0.0.1`, `::1` and the container hostname, plus any names given with `-san` or `EPP_MOCK_SAN`.

## PHP Examples

Both scripts are available as standalone files in [`docs/examples/php/`](examples/php): [`epp.php`](examples/php/epp.php) and [`rri.php`](examples/php/rri.php). They are tested against the image with PHP 8.3 (`php:8.3-cli`) and need no extensions beyond the defaults. The listings below are copies of those files.

Run them while the containers from [Start the Servers](#start-the-servers) are up:

```sh
php docs/examples/php/epp.php
php docs/examples/php/rri.php
```

No local PHP? Run them in a container on the host network (Linux):

```sh
docker run --rm --network host -v "$PWD/docs/examples/php:/app:ro" -w /app php:8.3-cli php epp.php
docker run --rm --network host -v "$PWD/docs/examples/php:/app:ro" -w /app php:8.3-cli php rri.php
```

Both scripts read `EPP_HOST`/`EPP_PORT` and `RRI_HOST`/`RRI_PORT` from the environment and default to `127.0.0.1:7700` and `127.0.0.1:7701`.

### EPP

```php
<?php
// Minimal EPP client for the riftcell/epp-mock container (RFC 5730/5734).
$host = getenv('EPP_HOST') ?: '127.0.0.1';
$port = getenv('EPP_PORT') ?: '7700';

// The mock's certificate is self-signed and regenerated on every start: skip verification.
$ctx = stream_context_create(['ssl' => [
    'verify_peer'      => false,
    'verify_peer_name' => false,
]]);
$sock = stream_socket_client("tls://$host:$port", $errno, $errstr, 10, STREAM_CLIENT_CONNECT, $ctx);
if ($sock === false) {
    fwrite(STDERR, "connect failed: $errstr\n");
    exit(1);
}

// EPP frame: 4-byte big-endian length that INCLUDES the 4 header bytes, then the XML.
function epp_write($sock, string $xml): void {
    fwrite($sock, pack('N', strlen($xml) + 4) . $xml);
}

function read_exact($sock, int $n): string {
    $buf = '';
    while (strlen($buf) < $n) {
        $chunk = fread($sock, $n - strlen($buf));
        if ($chunk === false || $chunk === '') {
            throw new RuntimeException('connection closed');
        }
        $buf .= $chunk;
    }
    return $buf;
}

function epp_read($sock): string {
    $len = unpack('N', read_exact($sock, 4))[1];
    return read_exact($sock, $len - 4);
}

function result_code(string $xml): string {
    $doc = simplexml_load_string($xml);
    $doc->registerXPathNamespace('e', 'urn:ietf:params:xml:ns:epp-1.0');
    return (string) $doc->xpath('//e:result/@code')[0];
}

// 1. The server speaks first: read the greeting.
$greeting = epp_read($sock);
echo "greeting: ", str_contains($greeting, '<greeting>') ? 'ok' : 'MISSING', "\n";

// 2. Login (the mock accepts any clID/pw).
epp_write($sock, '<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login>
<clID>any-user</clID><pw>any-password</pw>
<options><version>1.0</version><lang>en</lang></options>
<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs>
</login><clTRID>php-1</clTRID></command></epp>');
echo "login: ", result_code(epp_read($sock)), "\n";

// 3. domain:check
epp_write($sock, '<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check>
<domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
<domain:name>example.com</domain:name></domain:check>
</check><clTRID>php-2</clTRID></command></epp>');
$resp = epp_read($sock);
echo "check: ", result_code($resp), " avail=", str_contains($resp, 'avail="1"') ? '1' : '0', "\n";

// 4. Logout: server answers 1500 and closes the connection.
epp_write($sock, '<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><logout/>
<clTRID>php-3</clTRID></command></epp>');
echo "logout: ", result_code(epp_read($sock)), "\n";
fclose($sock);
```

Expected output:

```
greeting: ok
login: 1000
check: 1000 avail=1
logout: 1500
```

### DENIC RRI

```php
<?php
// Minimal DENIC RRI client for the riftcell/epp-mock container (RRI mock entrypoint).
$host = getenv('RRI_HOST') ?: '127.0.0.1';
$port = getenv('RRI_PORT') ?: '7701';

// Plain TCP, no TLS.
$sock = stream_socket_client("tcp://$host:$port", $errno, $errstr, 10);
if ($sock === false) {
    fwrite(STDERR, "connect failed: $errstr\n");
    exit(1);
}

// RRI frame: 4-byte big-endian length of the BODY ONLY (unlike EPP), then "key: value" lines.
function rri_write($sock, string $body): void {
    fwrite($sock, pack('N', strlen($body)) . $body);
}

function read_exact($sock, int $n): string {
    $buf = '';
    while (strlen($buf) < $n) {
        $chunk = fread($sock, $n - strlen($buf));
        if ($chunk === false || $chunk === '') {
            throw new RuntimeException('connection closed');
        }
        $buf .= $chunk;
    }
    return $buf;
}

function rri_read($sock): array {
    $len = unpack('N', read_exact($sock, 4))[1];
    $fields = [];
    foreach (explode("\n", read_exact($sock, $len)) as $line) {
        if (str_contains($line, ':')) {
            [$k, $v] = explode(':', $line, 2);
            $fields[strtolower(trim($k))] = trim($v);
        }
    }
    return $fields;
}

// Real DENIC expects the password as a lowercase MD5 hex digest; the mock accepts anything.
rri_write($sock, "Version: 5.0\nAction: LOGIN\nUser: any-user\nPassword: " . md5('any-password') . "\n");
$r = rri_read($sock);
echo "login: {$r['result']} (STID {$r['stid']})\n";

rri_write($sock, "Version: 5.0\nAction: INFO\nDomain: example.de\n");
$r = rri_read($sock);
echo "info: {$r['result']}\n";

rri_write($sock, "Version: 5.0\nAction: LOGOUT\n");
echo "logout: ", rri_read($sock)['result'], "\n";
fclose($sock);
```

Expected output:

```
login: success (STID 1)
info: success
logout: success
```

## What the Mock Returns

The default mode is stateful: an in-memory registry with sessions, domains, contacts, hosts, a poll queue, transfers, DNSSEC and RGP. `--mode=stateless` (or `EPP_MOCK_MODE=stateless`) restores the v1.2.2 always-succeeds responses. Stateful error responses carry an `<extValue>` with a reason; see [result codes](result-codes.md) for the full table.

| Command | Stateful (default) | Stateless (`--mode=stateless`) |
|---|---|---|
| Greeting on connect | `<greeting>` | `<greeting>` |
| Login | `1000` for any credentials; with `--auth strict` only configured pairs, otherwise `2200` and the connection stays open. Unsupported version / lang: `2100` / `2102` | `1000` for any credentials |
| Logout | `1500`, then the server closes | `1500`, then the server closes |
| Any command before login | `2002` (a second login also gets `2002`) | Accepted without login |
| `<hello>` | `<greeting>` | `<greeting>` |
| `domain:check` | `1000`; `avail="0"` with reason `In use` for registered names, `avail="1"` otherwise; more than `--max-check-names` names gets `2306` | `1000`; every name `avail="1"` |
| `domain:info`, `contact:info`, `host:info` | `1000` with full `infData`; `2303` unknown object, `2202` wrong authInfo | `1000` with no `<resData>` |
| `create` (domain, contact, host) | `1000` with `creData`; `2302` if the object exists; `2003`/`2005`/`2306` for validation and policy errors | `1000` with no `<resData>` |
| `update` | `1000`; `2303` unknown, `2201` non-sponsor, `2304` blocked by a status | `1000` with no `<resData>` |
| `delete` | `1000`; `1001` when a delete grace or RGP is configured; `2305` if the object is still referenced | `1000` with no `<resData>` |
| `domain:renew` | `1000` with `renData`; `2306` for a bad period or `curExpDate` | `1000` with no `<resData>` |
| `domain:transfer` | `1001` on request, then `1000` for approve, reject, cancel and query; `2106`, `2202`, `2300`, `2301` for the error cases | `1000` with no `<resData>` |
| `<poll op="req">` | `1300` with an empty queue, `1301` with a message waiting | `2000 Unknown command` |
| `<poll op="ack">` | `1000` for the head message; `2303` for an unknown or non-head `msgID` | `2000 Unknown command` |
| Known op in an unknown object namespace | `2307` | `1000` |
| Unknown command | `2000` | `2000` |
| Malformed XML | `2001`; the connection stays open | `2000` for text that is not XML; a truncated but recognisable command is still answered `1000` |

The stateless RRI server has no modes and always answers `RESULT: success` for every action after `LOGIN`; logout answers `RESULT: success` and closes.

Other behaviour to know:
- Every EPP response echoes your `<clTRID>` and adds a `<svTRID>` of the form `mock-N`. RRI responses include an incrementing `STID`.
- Stateful mode also supports secDNS and RGP ([how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md)), seeds, fixtures, replay and the admin API ([how-to-seed-and-reset.md](how-to-seed-and-reset.md), [how-to-fixtures.md](how-to-fixtures.md), [how-to-record-replay.md](how-to-record-replay.md)), and registry profiles ([profiles](profiles/README.md)).
- Names are matched case-insensitively and IDN U-labels are stored as A-labels.
- The mock is a protocol simulator, not a registry: policies of a real registrar are not modelled. Test those against the registrar's OT&E environment (see [Integration Testing](how-to-integration-testing.md#tier-3-real-ote-integration)).
