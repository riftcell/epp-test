# Security Policy

## Threat Model

The EPP Test Framework is a **development-time testing tool**, not a production service.

### What it protects

- **OT&E credentials** (EPP passwords, TLS client certificates) stored in `epp-test.yaml`
  config files. The framework reads these at test startup and never writes them to stdout,
  stderr, log files, or error messages.
- **Test output integrity** — no credential values appear in scenario results, JUnit XML,
  HTML reports, or Go test output.

### What it does not protect

- **Real EPP registry objects.** The framework is designed to target OT&E/sandbox environments
  only. Pointing it at a live production EPP endpoint is not a supported use case.
- **Network interception.** TLS between the test runner and the OT&E endpoint terminates at the
  registrar server. The framework does not add additional transport security beyond TLS 1.2.
- **Secrets committed to source control.** If `epp-test.yaml` with real credentials is committed
  to a repository, that is a misconfiguration — see Safe Usage Patterns below.

---

## Safe Usage Patterns for OT&E Credentials

**Never commit `epp-test.yaml` with real credentials.**

Use environment variables to supply sensitive fields in CI:

```bash
EPP_REGISTRARS_INTERNETX_PASSWORD=secret \
EPP_REGISTRARS_INTERNETX_USERNAME=user \
  go test -tags integration -run TestInternetX ./...
```

Environment variable format: `EPP_REGISTRARS_<NAME>_<FIELD>` where `<NAME>` is the registrar
key in uppercase and `<FIELD>` is the field name in uppercase. Example mappings:

| Env var | Config field |
|---------|-------------|
| `EPP_REGISTRARS_INTERNETX_HOST` | `registrars.internetx.host` |
| `EPP_REGISTRARS_INTERNETX_PASSWORD` | `registrars.internetx.password` |
| `EPP_REGISTRARS_DENIC_PASSWORD` | `registrars.denic.password` |

Add `epp-test.yaml` to your `.gitignore`:

```
epp-test.yaml
```

Commit only the example template (`configs/epp-test.example.yaml`) which contains no
real credentials.

---

## TLS Configuration

All EPP connections enforce a minimum of **TLS 1.2** (`tls.VersionTLS12`). This is set
in both the production adapter and the mock server:

| File | Setting |
|------|---------|
| `pkg/registrar/epp/connect.go:32` | `MinVersion: tls.VersionTLS12` |
| `pkg/mock/epp/server.go:92` | `MinVersion: tls.VersionTLS12` |

`InsecureSkipVerify` is **never set to `true`** in production code paths. References to
`InsecureSkipVerify` in the codebase are comments explaining why it must not be set, not
actual settings. This was confirmed by audit on 2026-06-29 (SEC-01).

Client certificate verification uses an `x509.CertPool` populated from the configured
`ca_file` field. The test path for mock servers uses `GenerateClientCert` to generate
ephemeral client certificates signed by a per-test CA — no shared long-lived test
certificates exist in the repository.

---

## Credential Hygiene

The DENIC RRI adapter transmits the login password as an **MD5 hex digest**, not as
plaintext. The hash is computed at the adapter boundary before calling `client.Login` —
the plaintext password value never appears on the wire or in any variable that could
reach a log statement.

Audit results (SEC-02, 2026-06-29):

- Zero `fmt.Sprint`/`log.*`/`t.Log` calls include password values in production code.
- The single `log.Printf` in `pkg/registrar/epp/connect.go` logs EPP service extension
  URI warnings only — no credential values.
- `pkg/registrar/rri/adapter.go:112` calls `a.client.Login(a.cfg.Username, md5Hex(a.cfg.Password))` —
  the MD5 hash is passed directly, not assigned to a variable or formatted into a string.

---

## Admin listener

`mock-epp-server` can expose an HTTP admin API (reset, clock control, state, poll enqueue, status). Rules:

- It is opt-in: there is no listener unless `--admin-addr` (or `EPP_MOCK_ADMIN_ADDR`) is set.
- `GET /healthz` is unauthenticated. Every other route needs `Authorization: Bearer <token>`; the token is compared in constant time (fixed-length digests).
- A non-loopback bind address is refused at startup without a token.
- `--admin-addr` must differ from `--addr`.
- Prefer `EPP_MOCK_ADMIN_TOKEN` over `--admin-token`: command-line flags are visible in process lists. The token is never logged.
- Never expose the admin port publicly. It can wipe and rewrite registry state.

### Testcontainers module

`eppmock.WithAdmin()` starts the listener inside the container on `0.0.0.0:7702` (`AdminPort` `7702/tcp`). Inside a container a loopback bind would not be reachable, so the module always sets a token. The container port is mapped to a random host port and is never fixed. The token is a random 128-bit value from `crypto/rand` and is passed only through the container environment variable `EPP_MOCK_ADMIN_TOKEN`, never as a command-line flag. `Reset` uses the token internally; a generated token is not exposed to the caller. Callers that need other endpoints use `eppmock.WithAdminToken(token)` to set a fixed token (it requires `WithAdmin`).

---

## Recording and Replay

Phase 16 adds recording sources (importing a client wire log with `mock-epp-server recording import`, the adapter `WithWireLog` tap, and the mock's `--record` self-tap) and `--replay`, which serves a recording as response fixtures.

**Make recordings only against OT&E or sandbox environments.** Never record production sessions.

### Risks

Recordings capture request and response bodies. Redaction is an allow-list applied on write, but recordings are sensitive even after redaction: object names at the strict level, DNSSEC digests, timing, registry behaviour and any free text the allow-list keeps can still identify a registrar, a customer or an environment. Treat recordings like test credentials.

### What is always protected

- login frames are never stored (request and response, at every redaction level).
- `pw`, `newPW` and `authInfo` values become `REDACTED-N`.
- Contact personal data (names, emails, phones, addresses) becomes synthetic values.
- Contact ids and clIDs are pseudonymised.
- Unknown extension namespaces are replaced with `REDACTED` and a warning is printed.
- Files are created with mode 0600. `--record` refuses an existing file; `recording import` overwrites one only with `--force`.
- A recording created by a run that fails before serving (startup error) is removed, so a rerun does not hit "file exists".

### `--redact=none`

`--redact=none` stores everything except login frames unredacted. It prints a WARNING and writes `redacted: false` in the header. Use it for local debugging only and never commit the result.

### CI protection

Run `mock-epp-server recording lint <file>` on every committed recording. Lint fails (exit 1) on a `redacted: false` header and on any leak heuristic (unredacted passwords, non-synthetic emails or phones, PEM blocks, bearer tokens and others). At `--replay` startup the same findings only warn and the server still runs. Example GitHub Actions step:

```yaml
- run: for f in testdata/recordings/*.yaml; do mock-epp-server recording lint "$f"; done
```

### Recording proxy trust model

`mock-epp-server --record out.yaml --upstream host:port` runs a recording proxy instead of the simulator. Its trust model:

- The proxy forwards only to the single fixed upstream `host:port` given at startup. It is not an open relay.
- It binds to loopback by default. Any other listen address needs `--allow-nonloopback-proxy`. The Docker image sets `EPP_MOCK_ADDR=0.0.0.0:7700`, so containers need the flag explicitly; publish the port only to localhost, for example `-p 127.0.0.1:7700:7700`.
- It terminates the client's TLS locally with the mock's self-signed certificate; clients must trust that certificate for this test setup only.
- Upstream TLS is always verified against `--upstream-ca` or the system roots. The proxy never uses InsecureSkipVerify and never writes a TLS key log.
- The EPP login (clID, password, new password) is passed through from the client to the upstream and is never stored or logged; only the line `proxy: login passthrough` is logged.
- A terminating proxy cannot forward the client's TLS certificate, so the registrar client certificate is supplied with `--upstream-cert` and `--upstream-key` (or `EPP_MOCK_UPSTREAM_CERT` and `EPP_MOCK_UPSTREAM_KEY`). Mount the files at runtime and never bake them into an image; their paths and contents are never logged.
- Use it only with OT&E or sandbox upstreams.

---

## Dependency Vulnerabilities

**govulncheck version:** v1.9.0
**Scan date:** 2026-12-14
**Go version at scan:** go1.26.12
**golang.org/x/net version at scan:** v0.64.0
**golang.org/x/text version at scan:** v0.44.0

**Result: No known vulnerabilities found.**

```
govulncheck ./...
No vulnerabilities found.
exit=0
```

At the 2026-06-29 baseline scan, 14 CVEs were identified and remediated:

- 13 stdlib CVEs (across `net/textproto`, `crypto/x509`, `crypto/tls`, `html/template`, `net`,
  `os`, `net/url`) — all fixed by upgrading the Go toolchain from go1.25 to go1.25.11.
- 1 CVE in `golang.org/x/net/idna` (GO-2026-5026, Punycode bypass) — fixed by upgrading
  `golang.org/x/net` from v0.32.0 to v0.55.0.

A 2026-08-20 follow-up scan found 6 additional CVEs disclosed after the baseline, all now
remediated:

- 4 stdlib CVEs — GO-2026-6091 (`html/template`, reached via `pkg/report/html.go`),
  GO-2026-6090 (`crypto/tls`, reached via the RRI/EPP TLS dial/read/write paths),
  GO-2026-5972 (`encoding/asn1`, reached via `pkg/mock/epp/tls.go` certificate generation),
  and GO-2026-5856 (`crypto/tls`, RRI/EPP TLS paths) — all fixed by raising the Go toolchain
  from go1.25.11 to go1.25.13.
- 1 CVE in `golang.org/x/text` — GO-2026-5970, reached via `NormalizeToACE` in
  `pkg/registrar/validate.go` — fixed by upgrading v0.37.0 -> v0.39.0.
- 1 CVE in `golang.org/x/net` — GO-2026-5942, a parser panic on invalid SVCB/HTTPS DNS
  records in `golang.org/x/net/dns/dnsmessage`, not reachable by this codebase's call
  graph but present in the required module — fixed by upgrading v0.55.0 -> v0.56.0.

A 2026-10-12 scan found further stdlib and `golang.org/x/net` CVEs after the go1.25 line
reached end of support (fixes ship only in go1.26.9), including GO-2026-6617, GO-2026-6613,
GO-2026-6612, GO-2026-6611 and GO-2026-6603 (`net/http` / HTTP/2), GO-2026-6608
(`net/textproto`), GO-2026-6607 (`crypto/tls` ECH) and GO-2026-6600 (`html/template`). All
remediated by raising the Go toolchain from go1.25.13 to go1.26.9 and upgrading
`golang.org/x/net` v0.56.0 -> v0.60.0 (which also moved `golang.org/x/text` to v0.42.0).

A 2026-12-09 scan found 2 reachable stdlib CVEs: GO-2026-6859 (`net/http` MaxBytesReader
header race) and GO-2026-6809 (`crypto/x509` distrust of compromised intermediates, reached
via the EPP TLS paths). Both were fixed by raising the Go toolchain from go1.26.9 to go1.26.11.
The same scan listed GO-2026-6866 and GO-2026-6860 in `golang.org/x/net/html`. The call graph
does not reach them, but `golang.org/x/net` was upgraded v0.60.0 -> v0.62.0 anyway (which also
moved `golang.org/x/text` to v0.43.0 and `golang.org/x/sys` to v0.49.0).

A 2026-12-14 scan found 2 reachable CVEs: GO-2026-7051 (excessive CPU use in IDNA processing in
`golang.org/x/net`, reached via `NormalizeToACE` in `pkg/registrar/validate.go` and the RRI
adapter's `TransferDomain`) and GO-2026-7052 (`net/http/httputil` ReverseProxy CPU use when
forwarding many trailers, reached via `cmd/mock-epp-server`). Fixed by upgrading
`golang.org/x/net` v0.62.0 -> v0.64.0 (which also moved `golang.org/x/text` to v0.44.0 and
`golang.org/x/sys` to v0.50.0) and raising the Go toolchain from go1.26.11 to go1.26.12.

No CVEs were accepted or deferred.

---

## Security Fixes

### v1.2.2 (2026-12-09)

Affects `riftcell/epp-mock` v1.2.1 and earlier. No behaviour change for valid input.

1. **Unbounded frame allocation (denial of service).** `mock-epp-server` allocated a buffer sized from the 4-byte frame header before reading the body, so a single header of `0xFFFFFFFF` forced a roughly 4 GiB allocation and could OOM a shared CI container. Fixed with `ReadFrameLimit`: oversize frames are rejected before allocation, logged, and the connection is closed. The default limit is 1 MiB and is configurable with `-max-frame` / `EPP_MOCK_MAX_FRAME`. The RRI path already had a 64 KiB cap; it is now configurable with `-max-frame` / `RRI_MOCK_MAX_FRAME`. The client adapter caps server response frames at 16 MiB.
2. **XML injection in responses.** `mock-epp-server` echoed `clTRID` and `domain:check` names into responses without escaping, so crafted values could inject markup. Values are now decoded and re-escaped with `xml.EscapeText`; plain identifiers produce byte-identical output.

### v1.3 hardening (Phase 7)

- **Input guards.** Frames with a DOCTYPE, a processing instruction other than the leading XML declaration, or nesting deeper than 64 are rejected with 2001 before use (no entity expansion); the connection stays open.
- **Idle timeout** (`-idle-timeout`, default 5m) replaces the absolute 5-minute connection lifetime; active sessions are no longer cut off.
- **Concurrent session cap** (`-max-sessions`, default 256): extra connections are logged and closed before the greeting.
- **Names-per-check cap** (`-max-check-names`, default 100): larger checks get 2306.
- **Fuzz targets** run on demand with `make fuzz`.

### v1.3.0

Security-relevant changes in v1.3.0 (mock-epp-server):

- **Input guards.** DOCTYPE, processing instructions other than the leading XML declaration and nesting deeper than 64 get 2001 before use; no entity expansion.
- **Resource limits.** `--max-sessions`, `--max-objects`, `--max-queue`, `--max-check-names`, `--max-ds-records` and `--idle-timeout` bound memory and connection use; `--max-frame` bounds frame size.
- **Admin listener.** Opt-in; bearer token with constant-time compare; non-loopback needs a token; `/healthz` is the only open route. The Testcontainers module passes the token by environment variable only.
- **Recording.** Strict redaction by default, login frames never stored, 0600 files, verified upstream TLS and a loopback-only proxy unless `--allow-nonloopback-proxy`; `recording lint` for CI.

## Responsible Disclosure

To report a security vulnerability in the EPP Test Framework:

1. **Email** the maintainer directly at **riftcell@gmail.com**.
2. Include a description of the vulnerability, steps to reproduce, and your assessment
   of the impact.
3. **Do not open a public GitHub issue** for security vulnerabilities — public disclosure
   before a fix is available puts users at risk.

A response will be sent within 5 business days. If you do not receive a response, follow
up by email. There is no formal bug bounty program.
