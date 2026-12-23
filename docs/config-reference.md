# Config Reference

This reference documents every field in `RegistrarConfig` (defined in `pkg/config/config.go`), its YAML key, Go type, environment variable override, whether it is required, its default value, and validation rules.

See [Getting Started](getting-started.md) for how to create and locate the config file. See [Architecture](architecture.md) for how config is consumed by adapters.

## Config File Discovery

`config.Load()` searches for `epp-test.yaml` in the following order (first match wins):

| Priority | Location |
|----------|----------|
| 1 | `$EPP_CONFIG_FILE` — absolute path in environment variable |
| 2 | `./epp-test.yaml` — current working directory |
| 3 | `$HOME/.epp-test/epp-test.yaml` — user home directory |

If no config file is found and no environment variables are set, `Load()` returns without error — but subsequent validation will fail if any registered registrar block is missing required fields.

## Top-Level Structure

```yaml
registrars:
  internetx:    # registrar key (see "Registrar Keys" below)
    host: ...
    port: ...
    # ...
  nicat:
    # ...
```

The top-level key is `registrars`. Its value is a map from registrar key to `RegistrarConfig`.

## RegistrarConfig Fields

| Field (YAML key) | Type | Env Var | Required | Default | Validation / Notes |
|------------------|------|---------|----------|---------|-------------------|
| `host` | `string` | `EPP_REGISTRARS_<NAME>_HOST` | Yes | — | Must be non-empty; hostname or IP of the EPP/RRI server |
| `port` | `int` | `EPP_REGISTRARS_<NAME>_PORT` | Yes | — | Must be non-zero; typically 700 for EPP |
| `username` | `string` | `EPP_REGISTRARS_<NAME>_USERNAME` | Yes | — | EPP login ID; supplied by the registrar |
| `password` | `string` | `EPP_REGISTRARS_<NAME>_PASSWORD` | Yes | — | EPP login password. DENIC: transmitted as MD5 hash (handled by adapter) |
| `cert_file` | `string` | `EPP_REGISTRARS_<NAME>_CERT_FILE` | No | `""` | Path to client TLS certificate PEM file (mutual TLS). Optional; omit if registrar does not require mTLS |
| `key_file` | `string` | `EPP_REGISTRARS_<NAME>_KEY_FILE` | No | `""` | Path to client TLS private key PEM file. Must be set if `cert_file` is set |
| `ca_file` | `string` | `EPP_REGISTRARS_<NAME>_CA_FILE` | No | `""` | Path to server CA certificate PEM file. Optional; if omitted, the system certificate pool is used |
| `extensions` | `[]string` | — | No | `[]` | List of EPP service extension URIs requested on `LOGIN`. Not overridable via env var (list type); set in YAML only. `urn:ietf:params:xml:ns:secDNS-1.1` and `urn:ietf:params:xml:ns:rgp-1.0` are opt-in: they enable the Go client's `SecDNSManager` and `RGPRestorer` operations and are sent at login only if the server greeting also advertises them (see [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#go-client-usage)) |

`<NAME>` in env var names is the registrar key in uppercase (e.g., `internetx` → `INTERNETX`).

### Required Fields

`host`, `port`, `username`, and `password` are required. If any of these are missing for a registrar block that appears in the config, `Load()` returns a validation error before any network connection is attempted.

### Validation Error Format

Validation errors follow the format `registrars.<name>.<field>: required`. Multiple missing fields are joined into a single error via `errors.Join`:

```text
registrars.internetx.host: required
registrars.internetx.password: required
```

## Registrar Keys

The four supported registrar keys are:

| Key | Registrar | Default Port |
|-----|-----------|-------------|
| `internetx` | InternetX EPP | 700 |
| `nicat` | NiCAT (nic.at) EPP | 700 |
| `eurid` | EURid EPP | 700 |
| `denic` | DENIC RRI (via `DENICAdapter`) | 700 |

## Environment Variable Convention

Environment variable overrides follow the pattern:

```
EPP_REGISTRARS_<NAME>_<FIELD>
```

where `<NAME>` is the registrar key in uppercase and `<FIELD>` is the YAML field name in uppercase with underscores. Examples:

```sh
EPP_REGISTRARS_INTERNETX_HOST=epp.internetx.de
EPP_REGISTRARS_INTERNETX_PASSWORD=prod-secret
EPP_REGISTRARS_NICAT_CERT_FILE=/run/secrets/nicat-client.pem
EPP_REGISTRARS_DENIC_USERNAME=denic-registrar
```

### Known Registrar Limitation

Viper's `AutomaticEnv` works for statically known struct keys. For the `map[string]RegistrarConfig` structure keyed by registrar name, env var overrides require explicit `BindEnv` calls per field. The four registrar names above are explicitly bound in `config.Load()`.

**For unknown registrar keys** (e.g., a fifth custom registrar): supply a complete `epp-test.yaml` with all fields populated. You can override credential fields via `EPP_REGISTRARS_<NAME>_<FIELD>` only if you add explicit `BindEnv` calls for that key in `pkg/config/config.go`.

## Worked Example

### Full YAML Config

```yaml
# epp-test.yaml
# Copy from configs/epp-test.example.yaml and fill in your OT&E credentials.
# Do NOT commit this file with real credentials.

registrars:
  internetx:
    host: epp.internetx.de
    port: 700
    username: test-user
    password: secret
    cert_file: /certs/internetx/client.pem
    key_file: /certs/internetx/client.key
    ca_file: /certs/internetx/ca.pem
    extensions:
      - urn:ietf:params:xml:ns:domain-1.0
      - urn:ietf:params:xml:ns:contact-1.0
      - urn:ietf:params:xml:ns:host-1.0

  nicat:
    host: epp.nic.at
    port: 700
    username: nic-user
    password: nic-secret
    cert_file: /certs/nicat/client.pem
    key_file: /certs/nicat/client.key
    extensions:
      - http://www.nic.at/xsd/at-ext-verification-1.0

  eurid:
    host: epp.eurid.eu
    port: 700
    username: eurid-user
    password: eurid-secret
    extensions:
      - http://www.eurid.eu/xml/epp/contact-ext-1.3
      - http://www.eurid.eu/xml/epp/domain-ext-2.4

  denic:
    host: epp.denic.de
    port: 700
    username: denic-user
    password: denic-secret
    extensions: []
```

### CI: Environment Variables Only

For CI pipelines, supply credentials via environment variables and keep a minimal YAML in the repository (without credentials):

```sh
# Minimal epp-test.yaml checked into the repo (no credentials):
#   registrars:
#     internetx:
#       host: epp.internetx.de
#       port: 700
#       username: ci-user
#       password: placeholder   # overridden by env var below

# CI invocation:
EPP_REGISTRARS_INTERNETX_PASSWORD=real-secret \
EPP_REGISTRARS_INTERNETX_CERT_FILE=/run/secrets/internetx-client.pem \
EPP_REGISTRARS_INTERNETX_KEY_FILE=/run/secrets/internetx-client.key \
  go test -tags integration -run TestInternetX ./...
```

The `EPP_CONFIG_FILE` variable can point to a config file in a secrets volume if the default discovery path is not suitable:

```sh
EPP_CONFIG_FILE=/run/secrets/epp-test.yaml \
  go test -tags integration ./...
```

## mock-epp-server flags and environment

This section is the complete reference for `cmd/mock-epp-server`. Every flag has an environment variable except `-version`, `-fault-profile` and the fault-injection flags (these have no env var; the fault flags are set per run or in a fault-profile YAML file). Precedence is built-in default < profile < env var < explicit flag. Flags may be written with one or two dashes (`-addr` or `--addr`). See [how-to-fault-injection.md](how-to-fault-injection.md) for fault semantics.

### Build info

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `--version` | none | off | Print `mock-epp-server <version>` and exit 0. The version is set at build time with `-ldflags "-X main.version=<v>"` (the Makefile and Dockerfile do this). The server also logs `mock-epp-server: version=<version>` at startup. |

### Listener and TLS

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-addr` | `EPP_MOCK_ADDR` | `127.0.0.1:7700` | TCP listen address (host:port). The Docker image sets `EPP_MOCK_ADDR=0.0.0.0:7700`. |
| `-san` | `EPP_MOCK_SAN` | none | Comma-separated extra certificate SANs (IPs and DNS names), for example a Docker Compose service name. The server uses a generated self-signed certificate and does not require client certificates. |
| `-max-frame` | `EPP_MOCK_MAX_FRAME` | `1048576` | Maximum frame payload in bytes. A larger frame is logged and the connection is closed. |

### Session and auth



| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-mode` | `EPP_MOCK_MODE` | `stateful` | `stateful` runs the session state machine. `stateless` restores v1.2.2 behaviour. |
| `-auth` | `EPP_MOCK_AUTH` | `any` | `any` accepts every login. `strict` accepts only configured users (`2200` otherwise). |
| `-auth-file` | `EPP_MOCK_AUTH_FILE` | none | YAML users file for `--auth strict`. |
| (no flag) | `EPP_MOCK_AUTH_USERS` | none | `id:pw,id2:pw2`. Split on the first colon. Passwords cannot contain commas; use `--auth-file` instead. |
| `-strict-services` | `EPP_MOCK_STRICT_SERVICES` | `false` | Reject undeclared services (`2307` for objects, `2103` for extensions). |

Rules:

- Precedence is flag, then env var, then default.
- Invalid values fail startup.
- File entries override env entries for the same ID.
- `--auth strict` with no users fails startup.
- `--auth-file` without `--auth strict` fails startup.
- `EPP_MOCK_AUTH_USERS` without strict auth is ignored, with a warning.
- Auth and strict-services are ignored, with a warning, in stateless mode.
- A successful strict login with `<newPW>` changes that ID's password until the process restarts.

Auth file schema:

```yaml
# users.yaml: unknown keys are rejected
users:
  - id: registrar-a
    password: change-me
  - id: registrar-b
    password: change-me-too
```

### Registry profile

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-profile` | `EPP_MOCK_PROFILE` | `generic` | `generic`, `nicat`, `internetx` or `eurid`. Named profiles are documentation-based, not OT&E-verified and need `-mode stateful` (exit 2 otherwise; an unknown name also exits 2). Not the same as `-fault-profile`. |

| `-profile-file` | `EPP_MOCK_PROFILE_FILE` | none | Path to a user-defined profile YAML file (stateful only; exclusive with `-profile`, exit 2). Not verified against any registry. See [profile-files.md](profile-files.md). |

Precedence is built-in default, then profile, then env var, then explicit flag. `nicat` sets immediate transfer (an explicit `-transfer-window` or `EPP_MOCK_TRANSFER_WINDOW` turns it off); `eurid` sets a 40-day authInfo validity. The startup log lists what the profile set. The admin listener serves `GET /info` (bearer token, like `/state`) with the profile name, provenance and rule counts. In Go use `epp.WithProfile(name)`. See [profiles/README.md](profiles/README.md).

### Registry state, fixtures, replay, record and admin

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-state-scope` | `EPP_MOCK_STATE_SCOPE` | `global` | `global`: every connection shares one registry. `registrar`: each login ID gets its own isolated registry. `connection`: each connection starts with an empty registry that is discarded on close. |
| `-clock-start` | `EPP_MOCK_CLOCK_START` | real time at startup | RFC 3339 instant for the virtual clock. With the default frozen clock, dates in responses do not move while the server runs. |
| `-rand-seed` | `EPP_MOCK_RAND_SEED` | random, logged | Seed for generated values such as authInfo. The chosen seed is logged at startup. |
| `-delete-grace` | `EPP_MOCK_DELETE_GRACE` | `0` | Go duration (e.g. `24h`, `720h`). `0` deletes a domain immediately (1000). A positive value answers 1001 and keeps the domain in `pendingDelete` (info and check only; update, renew and delete get 2304) until the virtual clock passes deletion time + grace; the purge happens on the next command. Negative or invalid values fail startup. |
| `-rgp` | `EPP_MOCK_RGP` | `false` | `true` or `false`. Enables the RFC 3915 redemption grace period: delete answers 1001 and the domain enters `redemptionPeriod`, restorable with `rgp:restore`. Wins over `-delete-grace` (a warning is logged). See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md). |
| `-rgp-redemption` | `EPP_MOCK_RGP_REDEMPTION` | `720h` | Go duration. Length of the redemptionPeriod on the virtual clock. Must be greater than 0. |
| `-rgp-pending-delete` | `EPP_MOCK_RGP_PENDING_DELETE` | `120h` | Go duration. Length of the pendingDelete phase after the redemptionPeriod, before the purge. Must be greater than 0. |
| `-rgp-pending-restore` | `EPP_MOCK_RGP_PENDING_RESTORE` | `168h` | Go duration. Window to send the restore report after a restore request; if it lapses the domain returns to redemptionPeriod. Must be greater than 0. |
| `-grace` | `EPP_MOCK_GRACE` | `false` | Opt-in RFC 3915 grace statuses (`addPeriod`, `renewPeriod`, `autoRenewPeriod`, `transferPeriod`) shown as `rgp:rgpStatus` in domain info. Needs `-rgp` (startup error otherwise). Not related to `-delete-grace`. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#grace-periods-and-expiry-opt-in). |
| `-add-grace` | `EPP_MOCK_ADD_GRACE` | `0` (= 5d with `-grace`) | Go duration, length of the addPeriod. `0` means the 5 day default; negative values fail startup. A delete inside the addPeriod purges at once. |
| `-renew-grace` | `EPP_MOCK_RENEW_GRACE` | `0` (= 5d with `-grace`) | Go duration, length of the renewPeriod after an explicit renew. |
| `-autorenew-grace` | `EPP_MOCK_AUTORENEW_GRACE` | `0` (= 45d with `-grace`) | Go duration, length of the autoRenewPeriod after an auto-renew (see `-exdate-mode`). |
| `-transfer-grace` | `EPP_MOCK_TRANSFER_GRACE` | `0` (= 5d with `-grace`) | Go duration, length of the transferPeriod after a transfer completes. |
| `-lifecycle-defaults` | `EPP_MOCK_LIFECYCLE_DEFAULTS` | `false` | Apply the lifecycle default set of the built-in `-profile` (nicat, internetx, eurid). Needs a built-in profile and stateful mode, otherwise exit 2. Explicit flags and env vars (including `0` and `none`) win; the startup log shows the source of each value. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none). |
| `-exdate-mode` | `EPP_MOCK_EXDATE_MODE` | `off` | `off`, `autorenew` or `expire`. What happens when the virtual clock passes a domain's exDate. `off`: nothing (v1.3). `autorenew`: exDate moves forward 12 months, an autoRenewPeriod opens (with `-grace`). `expire`: server-initiated delete (RGP redemption with `-rgp`, `pendingDelete` with `-delete-grace`, else immediate purge). Other values fail startup. |
| `-transfer-lock` | `EPP_MOCK_TRANSFER_LOCK` | `0` (off) | Go duration. A transfer request is refused with 2304 for this long after the later of crDate and trDate. `0` disables the lock. |
| `-contact-transfer` | `EPP_MOCK_CONTACT_TRANSFER` | `false` | Enables `contact:transfer` (request, query, approve, reject, cancel). Off: `contact:transfer` keeps answering 2101. See [how-to-contacts.md](how-to-contacts.md#contact-transfer-opt-in). |
| `-poll-events` | `EPP_MOCK_POLL_EVENTS` | none | Comma list of server-initiated poll message classes: `purge`, `expiry`, `autorenew`, `restore`, `status`, `registry_lock`, `registry_unlock`, `suspend`, `reinstate`, `contact_cleanup`, or `all`. Empty adds no messages (queue and msgIDs identical to v1.3). See [how-to-polling.md](how-to-polling.md#server-initiated-messages-opt-in). |
| `-poll-event-pandata` | `EPP_MOCK_POLL_EVENT_PANDATA` | `false` (off) | Attach `domain:panData` to the `registry_lock`, `registry_unlock`, `suspend` and `reinstate` poll messages. `contact_cleanup` never gets panData. Off: messages carry text only. |
| `-quarantine` | `EPP_MOCK_QUARANTINE` | `none` (off) | Go duration. EURid-style quarantine: a delete (and an expiry under exdate-mode `expire`) freezes the domain for this long; its last sponsor restores it with `domain:renew`; at the end it is purged with one `quarantine_purge` poll message. `none` or `0` is off. Cannot be combined with `-rgp` or `-delete-grace` (exit 2). `-lifecycle-defaults` with the eurid profile sets 960h (40 days). |
| `-host-attr` | `EPP_MOCK_HOST_ATTR` | `false` (off) | Accept inline nameservers (`domain:hostAttr`, RFC 5731) on domain create and update. Off: `hostAttr` answers 2102. One form per domain; see [how-to-domains.md](how-to-domains.md#obj-09-inline-nameservers-hostattr). `-lifecycle-defaults` turns it on for nicat and internetx. |
| `-restore-mode` | `EPP_MOCK_RESTORE_MODE` | `report` | `report`: `rgp:restore op="request"` enters pendingRestore and `op="report"` completes it. `request`: the request restores at once and a later report answers 2304. Any other value exits 2. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#prof-24-restore-on-request). |
| `-poll-format` | `EPP_MOCK_POLL_FORMAT` | `generic` | `generic`: server-initiated poll messages carry the registry-neutral text and payloads. `profile`: the profile renders its own message format (nicat `at-ext-message`, eurid `poll-1.2:pollData`, internetx `domainrobot:foa3Notify` and `job`). It changes how a message looks, not which are queued (`-poll-events` decides that). `-lifecycle-defaults` sets `profile` for nicat, eurid and internetx. Any other value exits 2. See [how-to-polling.md](how-to-polling.md#poll-formats). |
| `-validate-requests` | `EPP_MOCK_VALIDATE_REQUESTS` | `off` | Check every request against the embedded EPP schemas: `off`, `warn` (log and count, processing continues unchanged) or `reject` (answer 2001 with an extValue naming the offending element; the frame never reaches the fault engine or state). Applies in stateful, scripted/classified and legacy modes; replay is excluded; pre-login replies are generic (no extValue). Counted as `epp_mock_xsd_failures_total{direction="request"}`. Any other value exits 2. |
| `-xsd-dir` | `EPP_MOCK_XSD_DIR` | none | Directory whose top-level `*.xsd` files are loaded as extra schemas for `--validate-responses` and `--validate-requests`, so a previously skipped extension namespace is validated strictly. A file whose `targetNamespace` equals a bundled schema's replaces it (the startup log lists every override); an extra file with the same name as a bundled one wins by name. A missing directory or a schema that will not load exits 2 naming the file. No effect without a validation option. Go: `epp.WithXSDDir`. |
| `-validate-responses` | `EPP_MOCK_VALIDATE_RESPONSES` | `off` | Check every generated response against the embedded EPP schemas. Never changes wire bytes; failures are logged and counted on /metrics as `epp_mock_xsd_failures_total{direction="response"}`. An unparsable env value exits 2. |
| `-validate-responses-include-replay` | `EPP_MOCK_VALIDATE_RESPONSES_INCLUDE_REPLAY` | `off` | Also check replayed and fixture responses. Needs `-validate-responses`, otherwise exits 2. Never changes wire bytes; failures are logged and counted on /metrics as `epp_mock_xsd_failures_total{direction="response"}`. |
| `-contact-cleanup-interval` | `EPP_MOCK_CONTACT_CLEANUP_INTERVAL` | `none` (off) | Go duration. Delete unreferenced contacts each time the virtual clock crosses a multiple of this interval counted from the clock start; one `contact_cleanup` poll message per deleted contact. `none` or `0` is off. Several boundaries crossed in one clock move run one cleanup. See [how-to-contacts.md](how-to-contacts.md#contact-cleanup). |
| `-pending-actions` | `EPP_MOCK_PENDING_ACTIONS` | none (off) | Comma list of `create`, `renew`, `transfer`, `update`, or `all`. Those commands answer 1001 and wait for `POST /pending/approve` or `/pending/deny`; an invalid list exits 2. See [how-to-polling.md](how-to-polling.md#pending-actions-1001). |
| `-max-ds-records` | `EPP_MOCK_MAX_DS_RECORDS` | `8` | Maximum secDNS DS records per domain; more get 2306. Must be at least 1. |
| `-clock` | `EPP_MOCK_CLOCK` | `frozen` | `frozen`: the virtual clock moves only when advanced. `running`: the virtual clock follows real time from `-clock-start`, so pending transfers auto-approve without clock control. Any other value fails startup. |
| `-transfer-window` | `EPP_MOCK_TRANSFER_WINDOW` | `15s` | Go duration. A pending domain transfer is auto-approved once the virtual clock passes request time + this window. `0` disables auto-approval. Negative or invalid values fail startup. |
| `-poll-piggyback` | `EPP_MOCK_POLL_PIGGYBACK` | `false` | `true` or `false`. When true, every response after login carries `<msgQ count id/>` while the poll queue is non-empty. |
| `-seed` | `EPP_MOCK_SEED` | none | Path to a YAML seed file loaded at startup and restored by reset. A missing file or any seed error fails startup. Ignored, with a warning, in stateless mode. See [how-to-seed-and-reset.md](how-to-seed-and-reset.md). |
| `-fixtures` | `EPP_MOCK_FIXTURES` | none | Path to a YAML response-fixture file, layered fault -> fixture -> replay -> profile -> core. A missing file or any lint error fails startup (every problem is listed). Works in both modes; `effect: core` fails startup in stateless mode. Validate with `mock-epp-server fixtures lint <file>` (exit 0 valid, 1 errors, 2 usage). See [how-to-fixtures.md](how-to-fixtures.md). |
| `-replay` | `EPP_MOCK_REPLAY` | none | Path to a Phase 16 recording served as response fixtures after `-fixtures` (fault -> fixture -> replay -> profile -> core). Create one with `mock-epp-server recording import`; validate with `mock-epp-server recording lint <file>` (exit 0 clean, 1 findings, 2 usage). See [how-to-record-replay.md](how-to-record-replay.md). |
| `-replay-strict` | `EPP_MOCK_REPLAY_STRICT` | false | Requires `-replay`. A command with no recorded response gets 2400 `replay: no recorded response for <command> <id>`; the session stays open. |
| `-record` | `EPP_MOCK_RECORD` | none | Self-tap: record every exchange the mock serves to this new file (mode 0600, an existing file is refused). Login frames are never stored. |
| `-ca-file` | `EPP_MOCK_CA_FILE` | none | Write the generated CA certificate PEM to this path (0644) so clients can verify the server. Since v1.5.0. |
| `-fault-profile-yaml` | `EPP_MOCK_FAULT_PROFILE_YAML` | none | Inline fault profile as YAML or base64; exclusive with `-fault-profile`. Since v1.5.0. |
| `-seed-yaml` | `EPP_MOCK_SEED_YAML` | none | Inline seed as YAML or base64, same schema as `-seed`; exclusive with `-seed`. Since v1.5.0. |
| `-split-writes` | `EPP_MOCK_SPLIT_WRITES` | none | Write each response in chunks, `<bytes>[,<delay>]`, for example `5,10ms`. Since v1.5.0. |
| `-tls-cert` | `EPP_MOCK_TLS_CERT` | none (generated certificate) | PEM server certificate file instead of a generated CA-signed one; needs `-tls-key`. Since v1.5.0. |
| `-tls-key` | `EPP_MOCK_TLS_KEY` | none (generated certificate) | PEM private key file for `-tls-cert`. Since v1.5.0. |
| `-redact` | `EPP_MOCK_REDACT` | strict | Redaction level for `-record`: `strict`, `names` or `none` (unredacted, prints a warning). |
| `-upstream` | `EPP_MOCK_UPSTREAM` | none | Run as a recording proxy to this fixed `host:port` (verified TLS). Needs `-record`; conflicts with simulator flags such as `--state-scope`, `--clock*`, `--admin-*`, `--transfer-window`, `--rgp*`, `--poll-piggyback`, `--rand-seed`, `--delete-grace`, `--max-*`, `--auth*`, `--strict-services` (exit 2); the same settings supplied only through `EPP_MOCK_*` env vars log a warning and are ignored. See [how-to-record-replay.md](how-to-record-replay.md#recording-through-the-proxy). |
| `-upstream-cert` | `EPP_MOCK_UPSTREAM_CERT` | none | PEM client certificate file for upstream mutual TLS. Requires `-upstream-key`. Path and contents are never logged. |
| `-upstream-key` | `EPP_MOCK_UPSTREAM_KEY` | none | PEM client key file for upstream mutual TLS. |
| `-upstream-ca` | `EPP_MOCK_UPSTREAM_CA` | system roots | PEM CA bundle used to verify the upstream. |
| `-allow-nonloopback-proxy` | `EPP_MOCK_ALLOW_NONLOOPBACK_PROXY` | false | Allow the recording proxy to listen on a non-loopback address (required in Docker). |
| `-admin-addr` | `EPP_MOCK_ADMIN_ADDR` | none (no listener) | Opt-in HTTP admin listener, e.g. `127.0.0.1:8700`. A non-loopback address requires a token. Must differ from `-addr`. See [how-to-seed-and-reset.md](how-to-seed-and-reset.md#admin-api). |
| `-admin-token` | `EPP_MOCK_ADMIN_TOKEN` | none | Bearer token for the admin listener. Prefer the env var: flags are visible in process lists. The token is never logged. |

The admin listener also serves Prometheus metrics at `GET /metrics` (bearer token); see [observability.md](observability.md).

The nine duration flags (`-add-grace`, `-renew-grace`, `-autorenew-grace`, `-transfer-grace`, `-transfer-lock`, `-delete-grace`, `-rgp-redemption`, `-rgp-pending-delete`, `-rgp-pending-restore`) accept `none` to disable that window.

The nine lifecycle settings (`-grace` to `-poll-events`) are opt-in: with every default the mock behaves exactly as v1.3. They apply to the stateful mode only and are ignored (with a warning) in stateless mode. Mock policy choices that RFC 3915 leaves open are listed in [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#grace-periods-and-expiry-opt-in).

### eppmock typed options

The Go module `testcontainers/eppmock` maps options to the settings above (source: `testcontainers/eppmock/settings.txt`). A setting given through more than one of `WithEnv`, `WithArgs` and a typed option may repeat only when the values are identical; differing values return `ErrArgConflict`.

| Option | Flag | Env var | Min image |
|---|---|---|---|
| `WithMode` | `-mode` | `EPP_MOCK_MODE` | 1.3.0 |
| `WithProfile` | `-profile` | `EPP_MOCK_PROFILE` | 1.3.0 |
| `WithStateScope` | `-state-scope` | `EPP_MOCK_STATE_SCOPE` | 1.3.0 |
| `WithClockStart` | `-clock-start` | `EPP_MOCK_CLOCK_START` | 1.3.0 |
| `WithClock` | `-clock` | `EPP_MOCK_CLOCK` | 1.3.0 |
| `WithSeed` | `-seed` | `EPP_MOCK_SEED` | 1.3.0 |
| `WithFixtures` | `-fixtures` | `EPP_MOCK_FIXTURES` | 1.3.0 |
| `WithReplay` | `-replay` | `EPP_MOCK_REPLAY` | 1.3.0 |
| `WithReplayStrict` | `-replay-strict` | `EPP_MOCK_REPLAY_STRICT` | 1.3.0 |
| `WithAdmin` | `-admin-addr` | `EPP_MOCK_ADMIN_ADDR` | 1.3.0 |
| `WithAdminToken` | `-admin-token` | `EPP_MOCK_ADMIN_TOKEN` | 1.3.0 |
| `WithSAN` | `-san` | `EPP_MOCK_SAN` | any |
| `WithRGP` | `-rgp` | `EPP_MOCK_RGP` | 1.3.0 |
| `WithRGP` | `-rgp-redemption` | `EPP_MOCK_RGP_REDEMPTION` | 1.3.0 |
| `WithRGP` | `-rgp-pending-delete` | `EPP_MOCK_RGP_PENDING_DELETE` | 1.3.0 |
| `WithRGP` | `-rgp-pending-restore` | `EPP_MOCK_RGP_PENDING_RESTORE` | 1.3.0 |
| `WithTransferWindow` | `-transfer-window` | `EPP_MOCK_TRANSFER_WINDOW` | 1.3.0 |
| `WithDeleteGrace` | `-delete-grace` | `EPP_MOCK_DELETE_GRACE` | 1.3.0 |
| `WithRecord` | `-record` | `EPP_MOCK_RECORD` | 1.4.0 |
| `WithGrace` | `-grace`, `-add-grace`, `-renew-grace`, `-autorenew-grace`, `-transfer-grace` | `EPP_MOCK_GRACE` and `EPP_MOCK_*_GRACE` | 1.4.0 |
| `WithLifecycleDefaults` | `-lifecycle-defaults` | `EPP_MOCK_LIFECYCLE_DEFAULTS` | 1.5.0 |
| `WithExdateMode` | `-exdate-mode` | `EPP_MOCK_EXDATE_MODE` | 1.4.0 |
| `WithTransferLock` | `-transfer-lock` | `EPP_MOCK_TRANSFER_LOCK` | 1.4.0 |
| `WithContactTransfer` | `-contact-transfer` | `EPP_MOCK_CONTACT_TRANSFER` | 1.4.0 |
| `WithPollEvents` | `-poll-events` | `EPP_MOCK_POLL_EVENTS` | 1.4.0 (the registry event class names need 1.5.0) |
| `WithPollEventPanData` | `-poll-event-pandata` | `EPP_MOCK_POLL_EVENT_PANDATA` | 1.5.0 |
| `WithContactCleanupInterval` | `-contact-cleanup-interval` | `EPP_MOCK_CONTACT_CLEANUP_INTERVAL` | 1.5.0 |
| `WithQuarantine` | `-quarantine` | `EPP_MOCK_QUARANTINE` | 1.5.0 |
| `WithHostAttr` | `-host-attr` | `EPP_MOCK_HOST_ATTR` | 1.5.0 |
| `WithRestoreMode` | `-restore-mode` | `EPP_MOCK_RESTORE_MODE` | 1.5.0 |
| `WithPollFormat` | `-poll-format` | `EPP_MOCK_POLL_FORMAT` | 1.5.0 |
| `WithValidateRequests` | `-validate-requests` | `EPP_MOCK_VALIDATE_REQUESTS` | 1.5.0 |
| `WithXSDDir` | `-xsd-dir` | `EPP_MOCK_XSD_DIR` | 1.5.0 |
| `WithValidateResponses` | `-validate-responses` | `EPP_MOCK_VALIDATE_RESPONSES` | 1.5.0 |
| `WithValidateReplayedResponses` | `-validate-responses-include-replay` | `EPP_MOCK_VALIDATE_RESPONSES_INCLUDE_REPLAY` | 1.5.0 |
| `WithPendingActions` | `-pending-actions` | `EPP_MOCK_PENDING_ACTIONS` | 1.5.0 |
| `WithProfileFile`, `WithProfileFileBytes` | `-profile-file` | `EPP_MOCK_PROFILE_FILE` | 1.4.0 |
| `WithRecord` | `-redact` | `EPP_MOCK_REDACT` | 1.4.0 |
| `WithFaultProfileYAML` | `-fault-profile-yaml` | `EPP_MOCK_FAULT_PROFILE_YAML` | 1.5.0 |
| `WithSeedYAML` | `-seed-yaml` | `EPP_MOCK_SEED_YAML` | 1.5.0 |
| `WithSplitWrites` | `-split-writes` | `EPP_MOCK_SPLIT_WRITES` / `RRI_MOCK_SPLIT_WRITES` | 1.5.0 |
| `WithTLSFiles` | `-tls-cert`, `-tls-key` | `EPP_MOCK_TLS_CERT` / `EPP_MOCK_TLS_KEY` | 1.5.0 |
| `WithMalformedFrame` | `-malformed-frame` | `RRI_MOCK_MALFORMED_FRAME` | 1.5.0 |
| `WithRRIStateful` | `-mode` | `RRI_MOCK_MODE` | 1.5.0 |
| `WithRRIPreset` | `-profile` | `RRI_MOCK_PROFILE` | 1.5.0 |
| `WithRRIFaultMismatch` | `-fault-mismatch` | `RRI_MOCK_FAULT_MISMATCH` | 1.5.0 |
| `WithPollEvents` with `PollRegistryLock`, `PollRegistryUnlock`, `PollSuspend`, `PollReinstate` or `PollContactCleanup` | `-poll-events` | `EPP_MOCK_POLL_EVENTS` | 1.5.0 (other classes 1.4.0) |
| `GraceNone` | `-delete-grace` and the other grace flags (value `none`)` | `EPP_MOCK_DELETE_GRACE` | 1.5.0 |

`docker build .` now builds the mock-server image (the `mock-servers` stage is last). The conformance runner image needs `docker build --target conformance .`.

### Resource limits

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-idle-timeout` | `EPP_MOCK_IDLE_TIMEOUT` | `5m` | Close a connection after this long without a complete frame. `0` disables. |
| `-max-sessions` | `EPP_MOCK_MAX_SESSIONS` | `256` | Maximum concurrent connections. Extra connections are logged and closed before the greeting. |
| `-max-objects` | `EPP_MOCK_MAX_OBJECTS` | `100000` | Maximum stored objects (domains + contacts + hosts); more get 2400. |
| `-max-queue` | `EPP_MOCK_MAX_QUEUE` | `10000` | Maximum messages per poll queue. New messages are dropped and logged when full. |
| `-max-check-names` | `EPP_MOCK_MAX_CHECK_NAMES` | `100` | Maximum names per check command; more get 2306. |
| `-max-ds-records` | `EPP_MOCK_MAX_DS_RECORDS` | `8` | Maximum secDNS DS records per domain; more get 2306 (also listed in the state table above). |

### Fault injection

None of these flags has an env var. Command-line flags override values from the `-fault-profile` YAML file.

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-fault-profile` | none | none | Path to a YAML fault profile. Not the registry `-profile`. |
| `-connect-delay` | none | none | Sleep before the TLS greeting, for example `2s` or `500ms`. |
| `-login-mode` | none | none | Login fault: `always`, `flap`, `hang` or `disconnect`. |
| `-login-fail-count` | none | `0` | Login failures before login is allowed, in `flap` mode. |
| `-response-delay` | none | none | Global response delay, for example `100ms`. |
| `-disconnect-after` | none | `0` | Close the connection after N operations. `0` disables. |
| `-malformed-frame` | none | none | Send a malformed frame: `length_overflow`, `invalid_xml` or `garbage`. |
| `-fault-mismatch` | none | none | Operation substring (for example `domain:create`) that gets a mismatching response. |

### Subcommands

| Command | Meaning |
|---------|---------|
| `mock-epp-server fixtures lint <file>` | Validate a fixture file. `fixtures` takes ONE YAML file, the same single file that `-fixtures` takes. Exit 0 valid, 1 errors, 2 usage. |
| `mock-epp-server recording import [--format auto\|frames\|xml\|pcap] [--redact strict\|names\|none] [--port N]... -o <out.yaml> <in\|->` | Convert a capture into a recording file. |
| `mock-epp-server recording lint <file>` | Fail on unredacted secrets or personal data in a recording. Exit 0 clean, 1 findings, 2 usage. |

### Notes

Library note: the zero values of `eppsim.Config` mean a frozen clock, a transfer window of 0 (auto-approval disabled) and no piggyback. Only the CLI applies the 15s default window. Zero RGP periods mean the defaults (720h, 120h, 168h), and a zero `MaxDSRecords` means no cap in a bare `eppsim.Config` (`NewSimServer` and the CLI start from the default of 8).

**Library vs CLI transfer window.** The library default is 0: `eppsim.Config.TransferWindow` and `NewSimServer` leave a transfer pending until it is approved or rejected (the `nicat` profile completes immediately). The CLI `-transfer-window` default is 15s. The constants `eppsim.DefaultTransferWindow` and `epp.DefaultTransferWindow` (15s) let library users match the CLI with `epp.WithTransferWindow(epp.DefaultTransferWindow)`. `NewSimServer` with `WithReplayStrict` fails the test when no `WithReplayFile` source is given, like the CLI.

Rules:

- Precedence is flag, then env var, then default.
- Invalid values fail startup.
- `-state-scope`, `-clock-start`, `-rand-seed`, `-delete-grace`, `-clock`, `-transfer-window`, `-poll-piggyback`, the `-rgp*` flags and `-max-ds-records` are ignored, with a warning, in stateless mode.
- The three RGP periods must be greater than 0; zero or negative values fail startup.
- The same inputs with the same `--rand-seed` and `--clock-start` produce identical dates, ROIDs (`1-MOCK` domains, `C1-MOCK` contacts, `H1-MOCK` hosts), ordering and svTRIDs for a single sequential connection. svTRIDs are numbered server-wide, so concurrent connections interleave them.
- `-max-objects` counts domains + contacts + hosts per registry (per login ID in `registrar` scope).

Never commit a users file with real credentials.

## mock-rri-server flags

`cmd/mock-rri-server` (the DENIC RRI mock) shares the fault-injection flags above (`-fault-profile`, `-connect-delay`, `-login-mode`, `-login-fail-count`, `-response-delay`, `-disconnect-after`) and adds:

| Flag | Env var | Default | Meaning |
|------|---------|---------|---------|
| `-addr` | `RRI_MOCK_ADDR` | `127.0.0.1:7701` | TCP listen address. |
| `-max-frame` | `RRI_MOCK_MAX_FRAME` | `65536` | Maximum frame payload in bytes; larger frames are logged and the connection is closed. |
| `-admin-addr` | `RRI_MOCK_ADMIN_ADDR` | none (no admin listener) | Stateful admin API address host:port; no admin listener when unset. Since v1.5.0. |
| `-admin-token` | `RRI_MOCK_ADMIN_TOKEN` | none | Stateful admin API bearer token (prefer the env var over the flag). Since v1.5.0. |
| `-clock` | `RRI_MOCK_CLOCK` | frozen | Stateful clock, `frozen` or `running`. Since v1.5.0. |
| `-clock-start` | `RRI_MOCK_CLOCK_START` | now | Stateful virtual clock start (RFC 3339). Since v1.5.0. |
| `-failed-window` | `RRI_MOCK_FAILED_WINDOW` | 720h | Stateful failed-domain window, for example `24h` (preset `denic-test`: `24h`). Since v1.5.0. |
| `-failing-domain` | `RRI_MOCK_FAILING_DOMAIN` | none | Comma list of domains that fail the delegation check. Since v1.5.0. |
| `-failing-ns` | `RRI_MOCK_FAILING_NS` | none | Comma list of nameservers that fail the delegation check. Since v1.5.0. |
| `-fault-mismatch` | `RRI_MOCK_FAULT_MISMATCH` | none | Mismatch fault selector, for example `domain:info`, `contact:check`, `domain:*` or `*`. Since v1.5.0. |
| `-malformed-frame` | `RRI_MOCK_MALFORMED_FRAME` | none | Corrupt the first response: `length_overflow`, `length_huge`, `zero_length`, `short_header` or `truncate_close`. Since v1.5.0. |
| `-mode` | `RRI_MOCK_MODE` | scripted (v1.4 behaviour) | `scripted` keeps v1.4 behaviour; `stateful` runs the documentation-based stateful simulator. Since v1.5.0. |
| `-profile` | `RRI_MOCK_PROFILE` | none | Stateful preset, `generic` or `denic-test`. Since v1.5.0. |
| `-rand-seed` | `RRI_MOCK_RAND_SEED` | random, logged | Seed for reproducible delay ranges; logged when random. Since v1.5.0. |
| `-rgp-redemption` | `RRI_MOCK_RGP_REDEMPTION` | 720h | Stateful redemption period, for example `24h` (preset `denic-test`: `24h`). Since v1.5.0. |
| `-seed-file` | `RRI_MOCK_SEED` | none | Stateful seed YAML file. Since v1.5.0. |
| `-seed-yaml` | `RRI_MOCK_SEED_YAML` | none | Stateful seed as inline YAML or base64. Since v1.5.0. |
| `-split-writes` | `RRI_MOCK_SPLIT_WRITES` | none | Write responses in pieces, `<bytes>[,<pause>]`, for example `8,10ms`. Since v1.5.0. |
| `-user` | `RRI_MOCK_USERS` | none (open login) | Stateful login `ID:MD5HEX`, repeatable; the env var takes a comma list. No users means open login. Since v1.5.0. |
