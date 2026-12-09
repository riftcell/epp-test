<!-- Paste into Docker Hub > riftcell/epp-mock > Overview -->
# riftcell/epp-mock

A local mock EPP server (TLS, RFC 5730/5734) and a DENIC RRI mock server for testing EPP clients written in any language (PHP, Python, Java, Node, Go, ...). Both are static binaries in a `scratch` image. The mock is stateless and always succeeds unless you inject faults (login failures, delays, disconnects, malformed frames). It is not a full registry simulation: info commands return no `resData` and polling is unsupported.

## Quick run

```sh
# EPP over TLS on 127.0.0.1:7700
docker run --rm -p 7700:7700 riftcell/epp-mock:latest

# DENIC RRI over plain TCP on 127.0.0.1:7701
docker run --rm -p 7701:7701 --entrypoint /mock-rri-server riftcell/epp-mock:latest

# Fault injection: append flags, no -addr needed
docker run --rm -p 7700:7700 riftcell/epp-mock:latest --login-mode=always
```

Docker Compose (the client reaches the mock by service name; `-san` adds that name to the certificate):

```yaml
services:
  mock-epp:
    image: riftcell/epp-mock:latest
    command: ["-san", "mock-epp"]
  mock-rri:
    image: riftcell/epp-mock:latest
    entrypoint: ["/mock-rri-server"]
```

The EPP certificate is self-signed and regenerated on every start, so clients must skip verification in tests.

## Ports

| Port | Protocol |
| ---- | -------- |
| 7700 | EPP over TLS 1.2+ (no client certificate required) |
| 7701 | DENIC RRI over plain TCP |

## Environment variables

| Variable | Default in image | Meaning |
| -------- | ---------------- | ------- |
| `EPP_MOCK_ADDR` | `0.0.0.0:7700` | EPP listen address (`-addr` overrides it) |
| `RRI_MOCK_ADDR` | `0.0.0.0:7701` | RRI listen address (`-addr` overrides it) |
| `EPP_MOCK_MAX_FRAME` | `1048576` | Max frame payload in bytes (`-max-frame` overrides it); larger frames are logged and the connection closed |
| `RRI_MOCK_MAX_FRAME` | `65536` | Max frame payload in bytes (`-max-frame` overrides it); larger frames are logged and the connection closed |

## Flags

| Flag | EPP | RRI | Description |
| ---- | --- | --- | ----------- |
| `-addr` | yes | yes | TCP address to listen on (host:port) |
| `-max-frame` | yes | yes | Maximum frame payload in bytes (EPP default 1 MiB, RRI 64 KiB) |
| `-san` | yes | no | Comma-separated extra certificate SANs (hostnames or IPs), e.g. a Compose service name |
| `-fault-profile` | yes | yes | Path to a YAML fault profile (flags override YAML values) |
| `-connect-delay` | yes | yes | Sleep before the greeting (EPP) or first frame read (RRI), e.g. `2s`, `500ms` |
| `-login-mode` | yes | yes | Login fault: `always`, `flap`, `hang`, `disconnect` |
| `-login-fail-count` | yes | yes | Login failures before allowing in `flap` mode |
| `-response-delay` | yes | yes | Global response delay, e.g. `100ms` |
| `-disconnect-after` | yes | yes | Close after N operations, 0 = disabled |
| `-malformed-frame` | yes | no | `length_overflow`, `invalid_xml` or `garbage` |
| `-fault-mismatch` | yes | no | Operation substring for a mismatched response, e.g. `domain:create` |

## Framing

Both protocols use a 4-byte big-endian length header, but EPP counts it (total = 4 + body, RFC 5734) and RRI counts the body only.

## Tags

`latest` follows the newest release. Pin a version with a tag such as `v1.2.1`.

## CI

GitHub Actions `services:` and GitLab CI snippets: https://github.com/riftcell/epp-test/blob/main/docs/how-to-docker-mock.md#github-actions

## Links

- Source and README: https://github.com/riftcell/epp-test
- Docker mock guide: https://github.com/riftcell/epp-test/blob/main/docs/how-to-docker-mock.md
- PHP example clients: https://github.com/riftcell/epp-test/tree/main/docs/examples/php

License: MIT
