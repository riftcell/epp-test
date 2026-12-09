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

## Dependency Vulnerabilities

**govulncheck version:** v1.9.0
**Scan date:** 2026-12-09
**Go version at scan:** go1.26.11
**golang.org/x/net version at scan:** v0.62.0
**golang.org/x/text version at scan:** v0.43.0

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

No CVEs were accepted or deferred.

---

## Security Fixes

### v1.2.2 (2026-12-09)

Affects `riftcell/epp-mock` v1.2.1 and earlier. No behaviour change for valid input.

1. **Unbounded frame allocation (denial of service).** `mock-epp-server` allocated a buffer sized from the 4-byte frame header before reading the body, so a single header of `0xFFFFFFFF` forced a roughly 4 GiB allocation and could OOM a shared CI container. Fixed with `ReadFrameLimit`: oversize frames are rejected before allocation, logged, and the connection is closed. The default limit is 1 MiB and is configurable with `-max-frame` / `EPP_MOCK_MAX_FRAME`. The RRI path already had a 64 KiB cap; it is now configurable with `-max-frame` / `RRI_MOCK_MAX_FRAME`. The client adapter caps server response frames at 16 MiB.
2. **XML injection in responses.** `mock-epp-server` echoed `clTRID` and `domain:check` names into responses without escaping, so crafted values could inject markup. Values are now decoded and re-escaped with `xml.EscapeText`; plain identifiers produce byte-identical output.

## Responsible Disclosure

To report a security vulnerability in the EPP Test Framework:

1. **Email** the maintainer directly at **riftcell@gmail.com**.
2. Include a description of the vulnerability, steps to reproduce, and your assessment
   of the impact.
3. **Do not open a public GitHub issue** for security vulnerabilities — public disclosure
   before a fix is available puts users at risk.

A response will be sent within 5 business days. If you do not receive a response, follow
up by email. There is no formal bug bounty program.
