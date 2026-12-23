<!-- Paste into Docker Hub > riftcell/epp-mock > Overview -->
# riftcell/epp-mock

A local mock EPP server (TLS, RFC 5730/5734) and a DENIC RRI mock server for testing EPP clients written in any language (PHP, Python, Java, Node, Go, ...). Both are static binaries in a `scratch` image. Since v1.3.0 the EPP mock is a stateful in-memory registry by default (sessions, domains, contacts, hosts, poll queue, transfers, DNSSEC, RGP) with fault injection (login failures, delays, disconnects, malformed frames). Set `EPP_MOCK_MODE=stateless` (or pass `--mode=stateless`) for the v1.2.x always-succeeds behaviour. It is a protocol simulator, not a real registry.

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
| any (opt-in) | Admin HTTP API, only when `EPP_MOCK_ADMIN_ADDR` / `--admin-addr` is set |

## Environment variables

| Variable | Default in image | Meaning |
| -------- | ---------------- | ------- |
| `EPP_MOCK_ADDR` | `0.0.0.0:7700` | EPP listen address (`-addr` overrides it) |
| `RRI_MOCK_ADDR` | `0.0.0.0:7701` | RRI listen address (`-addr` overrides it) |
| `EPP_MOCK_MAX_FRAME` | `1048576` | Max frame payload in bytes (`-max-frame` overrides it); larger frames are logged and the connection closed |
| `EPP_MOCK_IDLE_TIMEOUT` | `5m` | Close an EPP connection after this long without a complete frame; `0` disables (`-idle-timeout` overrides it) |
| `EPP_MOCK_MAX_SESSIONS` | `256` | Max concurrent EPP connections; extra ones are logged and closed before the greeting (`-max-sessions`) |
| `EPP_MOCK_MAX_OBJECTS` | `100000` | Max stored objects per registry (domains + contacts + hosts); more get 2400 (`-max-objects`) |
| `EPP_MOCK_SAN` | unset | Comma-separated extra certificate SANs (hostnames or IPs), e.g. a Compose service name (`-san`) |
| `EPP_MOCK_MAX_QUEUE` | `10000` | Max messages per poll queue (`-max-queue`); new messages are dropped and logged when full |
| `EPP_MOCK_MAX_CHECK_NAMES` | `100` | Max names per check command; more get result 2306 (`-max-check-names`) |
| `EPP_MOCK_MODE` | `stateful` | `stateful` or `stateless` (v1.2.2 behaviour) (`-mode`) |
| `EPP_MOCK_AUTH` | `any` | `any` or `strict` (`-auth`) |
| `EPP_MOCK_AUTH_FILE` | unset | YAML users file for strict auth (`-auth-file`) |
| `EPP_MOCK_AUTH_USERS` | unset | `id:pw,id2:pw2` users for strict auth |
| `EPP_MOCK_STRICT_SERVICES` | `false` | Reject undeclared object and extension services (`-strict-services`) |
| `EPP_MOCK_STATE_SCOPE` | `global` | `global`, `registrar` or `connection` (`-state-scope`) |
| `EPP_MOCK_CLOCK_START` | unset | RFC 3339 virtual clock start (`-clock-start`) |
| `EPP_MOCK_RAND_SEED` | unset | PRNG seed; random and logged when unset (`-rand-seed`) |
| `EPP_MOCK_DELETE_GRACE` | `0` | pendingDelete duration before purge; 0 = immediate (`-delete-grace`) |
| `EPP_MOCK_CLOCK` | `frozen` | `frozen` or `running` virtual clock (`-clock`) |
| `EPP_MOCK_TRANSFER_WINDOW` | `15s` | Auto-approve pending transfers after this long; 0 disables (`-transfer-window`) |
| `EPP_MOCK_POLL_PIGGYBACK` | `false` | Add msgQ to every logged-in response (`-poll-piggyback`) |
| `EPP_MOCK_MAX_DS_RECORDS` | `8` | Max secDNS DS records per domain; more get 2306 (`-max-ds-records`) |
| `EPP_MOCK_RGP` | `false` | Enable the RFC 3915 redemption grace period (`-rgp`) |
| `EPP_MOCK_RGP_REDEMPTION` | `720h` | Length of the redemptionPeriod (`-rgp-redemption`) |
| `EPP_MOCK_RGP_PENDING_DELETE` | `120h` | Length of pendingDelete after redemption (`-rgp-pending-delete`) |
| `EPP_MOCK_RGP_PENDING_RESTORE` | `168h` | Window to send the restore report (`-rgp-pending-restore`) |
| `EPP_MOCK_GRACE`, `EPP_MOCK_EXDATE_MODE`, `EPP_MOCK_TRANSFER_LOCK`, `EPP_MOCK_CONTACT_TRANSFER`, `EPP_MOCK_POLL_EVENTS` | off | Opt-in lifecycle realism from v1.4.0: RFC 3915 grace periods, exDate auto-renew or expiry, transfer lock, contact transfer, server-initiated poll messages |
| `EPP_MOCK_ADD_GRACE`, `EPP_MOCK_RENEW_GRACE`, `EPP_MOCK_AUTORENEW_GRACE`, `EPP_MOCK_TRANSFER_GRACE` | `0` (5d, 5d, 45d, 5d) | Grace period lengths with `EPP_MOCK_GRACE` |
| `EPP_MOCK_HOST_ATTR` | `false` | Accept inline nameservers (`domain:hostAttr`) on domain create and update; off answers 2102 (`-host-attr`). `EPP_MOCK_LIFECYCLE_DEFAULTS` turns it on for the nicat and internetx profiles |
| `EPP_MOCK_RESTORE_MODE` | `report` | RGP restore flow: `report` (request then report) or `request` (the request restores at once); other values exit 2 (`-restore-mode`) |
| `EPP_MOCK_POLL_FORMAT` | `generic` | Poll message format: `generic` or `profile` (registry-specific payloads for nicat, eurid and internetx); other values exit 2 (`-poll-format`). `EPP_MOCK_LIFECYCLE_DEFAULTS` sets `profile` for those three profiles |
| `EPP_MOCK_PROFILE` | `generic` | Registry profile: `generic`, `nicat`, `internetx`, `eurid` (`-profile`) |
| `EPP_MOCK_PROFILE_FILE` | unset | Path to a user-defined profile YAML (`--profile-file`, stateful only) |
| `EPP_MOCK_SEED` | unset | Path to a YAML seed file (`-seed`) |
| `EPP_MOCK_FIXTURES` | unset | Path to a YAML response-fixture file (`-fixtures`) |
| `EPP_MOCK_REPLAY` | unset | Path to a recording served as fixtures (`-replay`) |
| `EPP_MOCK_REPLAY_STRICT` | `false` | Unrecorded commands get 2400; needs `-replay` (`-replay-strict`) |
| `EPP_MOCK_RECORD` | unset | Record every served exchange to this new file (`-record`) |
| `EPP_MOCK_REDACT` | `strict` | Redaction for `-record`: `strict`, `names` or `none` (unredacted, prints a warning) (`-redact`) |
| `EPP_MOCK_UPSTREAM` | unset | Run as a recording proxy to this `host:port`; needs `-record` (`-upstream`) |
| `EPP_MOCK_UPSTREAM_CERT`, `EPP_MOCK_UPSTREAM_KEY` | unset | PEM client certificate and key for upstream mutual TLS (`-upstream-cert`, `-upstream-key`) |
| `EPP_MOCK_UPSTREAM_CA` | system roots | PEM CA bundle that verifies the upstream (`-upstream-ca`) |
| `EPP_MOCK_ALLOW_NONLOOPBACK_PROXY` | `false` | Let the recording proxy listen off loopback; required in Docker (`-allow-nonloopback-proxy`) |
| `EPP_MOCK_ADMIN_ADDR` | unset | Opt-in admin HTTP listener address (`-admin-addr`); serves `GET /metrics` (Prometheus, bearer token) |
| `EPP_MOCK_ADMIN_TOKEN` | unset | Bearer token for the admin listener; required off loopback (`-admin-token`) |
| `RRI_MOCK_MAX_FRAME` | `65536` | Max frame payload in bytes (`-max-frame` overrides it); larger frames are logged and the connection closed |

## Flags

| Flag | EPP | RRI | Description |
| ---- | --- | --- | ----------- |
| `-addr` | yes | yes | TCP address to listen on (host:port) |
| `-max-frame` | yes | yes | Maximum frame payload in bytes (EPP default 1 MiB, RRI 64 KiB) |
| `-san` | yes | no | Comma-separated extra certificate SANs (hostnames or IPs), e.g. a Compose service name |
| `-profile` | yes | no | Registry profile: `generic` (default), `nicat`, `internetx`, `eurid`; named profiles are documentation-based, not OT&E-verified and need `-mode stateful` (env `EPP_MOCK_PROFILE`) |
| `-fault-profile` | yes | yes | Path to a YAML fault profile (flags override YAML values) |
| `-connect-delay` | yes | yes | Sleep before the greeting (EPP) or first frame read (RRI), e.g. `2s`, `500ms` |
| `-login-mode` | yes | yes | Login fault: `always`, `flap`, `hang`, `disconnect` |
| `-login-fail-count` | yes | yes | Login failures before allowing in `flap` mode |
| `-response-delay` | yes | yes | Global response delay, e.g. `100ms` |
| `-disconnect-after` | yes | yes | Close after N operations, 0 = disabled |
| `-malformed-frame` | yes | no | `length_overflow`, `invalid_xml` or `garbage` |
| `-fault-mismatch` | yes | no | Command name (any namespace prefix) for a mismatched response, e.g. `domain:create` |
| `-idle-timeout` | yes | no | Close a connection after this long without a complete frame (default `5m`, `0` disables) |
| `-max-sessions` | yes | no | Maximum concurrent connections (default 256) |
| `-max-objects` | yes | no | Maximum stored objects per registry (default 100000; domains + contacts + hosts; more get 2400) |
| `-max-queue` | yes | no | Maximum messages per poll queue (default 10000; new messages are dropped when full) |
| `-max-check-names` | yes | no | Maximum names per check command (default 100); more get 2306 |
| `-mode` | yes | no | `stateful` (default) or `stateless` |
| `-auth` | yes | no | `any` (default) or `strict` |
| `-auth-file` | yes | no | YAML users file for `-auth strict` |
| `-strict-services` | yes | no | Reject undeclared object (2307) and extension (2103) namespaces |
| `-state-scope` | yes | no | `global` (default), `registrar` or `connection` |
| `-clock-start` | yes | no | RFC 3339 virtual clock start (default: startup time) |
| `-rand-seed` | yes | no | PRNG seed (default: random, logged) |
| `-delete-grace` | yes | no | pendingDelete duration before purge (default 0 = immediate) |
| `-clock` | yes | no | `frozen` (default) or `running` virtual clock |
| `-transfer-window` | yes | no | Auto-approve pending transfers after this long (default 15s, 0 disables) |
| `-poll-piggyback` | yes | no | Add msgQ to every logged-in response (default false) |
| `-max-ds-records` | yes | no | Maximum secDNS DS records per domain (default 8) |
| `-rgp`, `-rgp-redemption`, `-rgp-pending-delete`, `-rgp-pending-restore` | yes | no | Redemption grace period switch and phase lengths |
| `-seed` | yes | no | YAML seed file loaded at startup and restored by reset |
| `-fixtures` | yes | no | YAML response-fixture file |
| `-replay`, `-replay-strict` | yes | no | Serve a recording as fixtures; strict mode answers 2400 for unrecorded commands |
| `-record`, `-upstream`, `-upstream-cert`, `-upstream-key`, `-upstream-ca` | yes | no | Self-tap recording and recording proxy |
| `-admin-addr`, `-admin-token` | yes | no | Opt-in admin HTTP listener and its Bearer token |
| `--version` | yes | yes | Print the version and exit |

The image carries `/licenses/internetx/` (licence and provenance) for the vendored InterNetX schemas.

## Modes

The default mode is `stateful`: a session state machine and an in-memory registry, with RFC 5730 result codes (commands before login get 2002, info commands return `resData`, poll works). `EPP_MOCK_MODE=stateless` restores the v1.2.x behaviour where everything succeeds with no `resData`. The second startup log line shows the active mode.

## Registry profiles

`EPP_MOCK_PROFILE` selects `generic` (default), `nicat`, `internetx` or `eurid`. The named profiles are documentation-based and not OT&E-verified, and need stateful mode. See https://github.com/riftcell/epp-test/blob/main/docs/profiles/README.md.

## Seed, fixtures and replay

Mount a file (`-v ./seed.yaml:/seed.yaml:ro`) or `docker cp` it into the container and pass `--seed /seed.yaml`, `--fixtures /fixtures.yaml` or `--replay /recording.yaml` (or the matching `EPP_MOCK_*` variables). A bad file fails startup with every error listed.

## Admin API

Opt-in: set `EPP_MOCK_ADMIN_ADDR=0.0.0.0:8700` and publish the port. A non-loopback bind fails startup unless `EPP_MOCK_ADMIN_TOKEN` is set. `GET /healthz` needs no token; `POST /reset`, clock control and `GET /state` need `Authorization: Bearer <token>`. Publish the port only to trusted networks.

## Version

```sh
docker run --rm riftcell/epp-mock:v1.5.0 --version
```

The image carries the label `org.opencontainers.image.version`, which the Go Testcontainers module reads.

## Framing

Both protocols use a 4-byte big-endian length header, but EPP counts it (total = 4 + body, RFC 5734) and RRI counts the body only.

## Tags

`latest` follows the newest release; pin `v1.5.0`. Since v1.3.0 the default mode is stateful; use `EPP_MOCK_MODE=stateless` for v1.2.x behaviour.

## CI

GitHub Actions `services:` and GitLab CI snippets (they work with a pinned tag such as `riftcell/epp-mock:v1.5.0`): https://github.com/riftcell/epp-test/blob/main/docs/how-to-docker-mock.md#github-actions

## Links

- Source and README: https://github.com/riftcell/epp-test
- Docker mock guide: https://github.com/riftcell/epp-test/blob/main/docs/how-to-docker-mock.md
- PHP example clients: https://github.com/riftcell/epp-test/tree/main/docs/examples/php

License: MIT
