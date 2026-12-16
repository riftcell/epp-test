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
| `epp_mock_faults_total` | counter | `kind` | both |
| `epp_mock_replay_total` | counter | `result` (`hit`, `miss`), always present | both |
| `epp_mock_objects` | gauge | `type` (`contact`, `domain`, `host`) | stateful only |
| `epp_mock_poll_queue_depth` | gauge | none (one total) | stateful only |
| `epp_mock_clock_seconds` | gauge | none (virtual clock, Unix seconds) | stateful only |

`command` is an allowlisted name such as `domain:check`, `login` or `hello` (the greeting is counted with code 1000); anything else is `other`. `code` is the real EPP result code. The nine fault kinds are `connect_disconnect`, `greeting_disconnect`, `login_deny`, `login_hang`, `login_disconnect`, `command_disconnect`, `mismatch`, `delay` and `malformed_frame`.

A replay hit is a command answered by a replay fixture. A miss is a real command with replay configured where no replay fixture answered it.

## Semantics and limits

- Counters are not reset by `POST /reset`. Gauges are derived from live state at scrape time.
- Stateless mode serves counters only. `epp_mock_objects`, `epp_mock_poll_queue_depth` and `epp_mock_clock_seconds` are omitted (the scrape still returns 200).
- `--state-scope registrar` sums all registrars. `--state-scope connection` omits the state gauges, as stateless does.
- Labels never contain registrar IDs, domain names, auth data, clTRIDs or msgIDs. A test enforces this with a denylist and a label allowlist.

## Go

```go
body, err := c.Metrics(ctx) // raw exposition text
```

`Metrics` needs `eppmock.WithAdmin()` and an image >= 1.4.0 (`ErrImageTooOld` otherwise, `ErrAdminDisabled` without admin).
