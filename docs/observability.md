# Observability: `GET /metrics`

The admin listener (`--admin-addr`) serves Prometheus text exposition (format 0.0.4) at `GET /metrics`. The route needs the same `Authorization: Bearer <token>` header as `/state`. There is no scraper bypass: `/healthz` is the only open route.

## Prometheus scrape config

```yaml
scrape_configs:
  - job_name: epp-mock
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials: <admin token>
    static_configs:
      - targets: ["127.0.0.1:8700"]
```

## Series

| Series | Type | Labels | Modes |
|--------|------|--------|-------|
| `epp_mock_build_info` | gauge | `version` | both |
| `epp_mock_connections_total` | counter | none | both |
| `epp_mock_sessions_active` | gauge | none (open connections) | both |
| `epp_mock_logins_total` | counter | `result` (`ok`, `failed`) | stateful only |
| `epp_mock_commands_total` | counter | `code`, `command` | both |
| `epp_mock_command_duration_seconds` | histogram | `command`, `result_class` (frame read to response write) | both |
| `epp_mock_faults_total` | counter | `kind` | both |
| `epp_mock_replay_total` | counter | `result` (`hit`, `miss`), always present | both |
| `epp_mock_objects` | gauge | `type` (`contact`, `domain`, `host`) | stateful only |
| `epp_mock_poll_queue_depth` | gauge | none (one total) | stateful only |
| `epp_mock_clock_seconds` | gauge | none (virtual clock, Unix seconds) | stateful only |
| `epp_mock_xsd_failures_total` | counter | `direction` (`request`, `response`), `outcome` (`warn`, `reject`, `logged`) | both; only present when a validation option is enabled |

`command` is an allowlisted name such as `domain:check`, `login` or `hello` (the greeting is counted with code 1000); anything else is `other`. `code` is the real EPP result code. The nine fault kinds are `connect_disconnect`, `greeting_disconnect`, `login_deny`, `login_hang`, `login_disconnect`, `command_disconnect`, `mismatch`, `delay` and `malformed_frame`.

A replay hit is a command answered by a replay fixture.

`epp_mock_xsd_failures_total` counts schema failures. Requests count as `warn` or `reject` (`--validate-requests`), generated responses as `logged` (`--validate-responses`). The series appears only when a validation option is enabled, so a default start exports exactly the v1.4 series.

### RRI mock series

The stateful RRI mock serves its own `rri_mock_*` series on the same `GET /metrics` route (token protected): `rri_mock_build_info`, `rri_mock_connections_total`, `rri_mock_sessions_active`, `rri_mock_logins_total{result}`, `rri_mock_commands_total{action,result}`, `rri_mock_command_duration_seconds{action,result}`, `rri_mock_domains`, `rri_mock_queue_depth` and `rri_mock_clock_seconds`. The names are defined by the mock, not by DENIC. `RRIContainer.Metrics` returns the text and `RRIContainer.Latency` a latency snapshot; both need image 1.5.0 or newer. Documentation-based, not OT&E-verified. A miss is a real command with replay configured where no replay fixture answered it.

## Semantics and limits

- Counters are not reset by `POST /reset`. Gauges are derived from live state at scrape time.
- Stateless mode serves counters only. `epp_mock_objects`, `epp_mock_poll_queue_depth` and `epp_mock_clock_seconds` are omitted (the scrape still returns 200).
- `--state-scope registrar` sums all registrars. `--state-scope connection` omits the state gauges, as stateless does.
- Labels never contain registrar IDs, domain names, auth data, clTRIDs or msgIDs. A test enforces this with a denylist and a label allowlist.

## Command latency

`epp_mock_command_duration_seconds{command,result_class}` is a histogram of how long the mock took to answer each command.

- `result_class` is `ok` (1xxx), `client_error` (2000-2499) or `server_error` (2500-2599). The exact code stays on `epp_mock_commands_total`.
- The 16 fixed buckets in seconds are `0.00005, 0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5` plus `+Inf`. There is no flag to change them.
- The latency is wall time from a complete command frame read to the end of the response write, including injected fault delays. `hello` is excluded. The sample is recorded just after the response write returns, so a client that has just read a response can briefly see the histogram without it: poll (for example with `require.Eventually`) rather than reading once.
- Responses with an unparsed or out-of-range code, and commands that never get a response (hang, disconnect faults, failed writes), are not observed.
- `command` values are a subset of those on `epp_mock_commands_total`, so the two join on `command`.

```promql
histogram_quantile(0.99, sum by (le, command) (rate(epp_mock_command_duration_seconds_bucket[1m])))
```

### Typed access

In process, read the histogram without parsing text:

```go
lat := sim.Latency()
s, ok := lat.Find("domain:check", "ok")
// s.Count is the number of answered domain:check commands; s.Buckets are cumulative, the last has UpperBound +Inf
// The sample is recorded just after the response write, so right after a command poll until ok (for example with require.Eventually)
```

With a container use `c.Latency(ctx)`; it needs `eppmock.WithAdmin()` and an image >= 1.5.0 (`ErrImageTooOld` otherwise). `c.Metrics(ctx)` still returns raw text, and eppmock `Metrics(ctx) raw text now includes the epp_mock_command_duration_seconds histogram series` in addition to the typed `Latency(ctx)`.

### Registry and format

The Docker and binary `/metrics` is served by prometheus/client_golang from a private registry: only `epp_mock_*` series, no Go runtime or process metrics. It still needs the admin token and answers `text/plain; version=0.0.4` (the Content-Type may carry an extra `escaping=` parameter). In-process `Metrics()` renders the same series with its own small renderer, so library users link no Prometheus code; HELP text, ordering and float formatting may differ.

### Binary size budget

For contributors: `make size-check` builds both release binaries with the Dockerfile flags and compares them with the caps in `scripts/size-budget.txt`. Raising a cap needs a reviewed change.

## Go

```go
body, err := c.Metrics(ctx) // raw exposition text
```

`Metrics` needs `eppmock.WithAdmin()` and an image >= 1.4.0 (`ErrImageTooOld` otherwise, `ErrAdminDisabled` without admin).

## Session information

**Problem.** Tests that check login, logout and drop behaviour need counters from the server. (MOCK-10)

**Switch on.** Flag: `--admin-addr` (the route works on every configuration). Env var: `EPP_MOCK_ADMIN_ADDR`. Go option: none needed; `sim.Sessions()` in pkg/mock/epp. eppmock option: `eppmock.WithAdmin()` and `Sessions(ctx)` on the container (image 1.5.0 or newer). Profile-file key: n/a.

**Lifecycle defaults.** No.

**Request and response.** `GET /sessions` answers 200 and works on every configuration:

```json
{"registrars":{"reg-a":{"logins":3,"logouts":2,"disconnects":1,"active":0}},"active":0}
```

In process use `sim.Sessions()` and `sim.Metrics()`; with a container `epp.Sessions(ctx)` (image >= 1.5.0). A disconnect is a logged-in session that ended without a logout command: client drop, idle timeout, closed by a reset, fault or shutdown. Counters are cumulative and never zeroed, so compare before and after. Only successful logins count.

**Poll message.** None.

**Source and confidence.** No ledger rule; mock observability feature. Sample: `examples/admin/sessions_logging_test.go`.


```go
before := sim.Sessions()
// ... log in, log out, drop a connection ...
after := sim.Sessions()
logins := after.Registrars["reg-a"].Logins - before.Registrars["reg-a"].Logins
```

## Routing logs

**Problem.** Simulator log lines go to stderr and mix with other test output. (MOCK-11)

**Switch on.** Flag: n/a, the standalone server logs to stderr. Env var: n/a. Go option: `epp.WithLogger(t.Logf)` or `epp.WithLogOutput(w)` in pkg/mock/epp. eppmock option: n/a, read the container log. Profile-file key: n/a.

**Lifecycle defaults.** No.

**Request and response.** `WithLogger(t.Logf)` or `WithLogOutput(w)` sends the lines elsewhere. The last of the two options wins, the setting is per SimServer and the default is stderr.

```go
sim := eppmock.NewSimServer(t, eppmock.WithLogger(t.Logf))
// or: eppmock.WithLogOutput(&buf); the last of the two options wins
```

**Poll message.** None.

**Source and confidence.** No ledger rule; mock observability feature. Sample: `TestWithLoggerRoutesToTestLog` in `examples/admin/sessions_logging_test.go`.
