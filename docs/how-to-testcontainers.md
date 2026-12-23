# How-To: Testcontainers (Go)

The nested Go module `github.com/riftcell/epp-test/testcontainers/eppmock` starts the `riftcell/epp-mock` image from Go tests with [Testcontainers](https://golang.testcontainers.org/). It needs Docker. For clients in other languages see [How-To: Docker Mock](how-to-docker-mock.md).

## Install

```sh
go get github.com/riftcell/epp-test/testcontainers/eppmock@v0.4.0
```

The module is separate from the root module, so the root module has no Docker dependencies. Version v0.4.0 defaults to `riftcell/epp-mock:v1.5.0`.

## Start a server

```go
func TestMyClient(t *testing.T) {
    ctx := context.Background()
    epp, err := eppmock.RunEPP(ctx)
    if err != nil { t.Fatal(err) }
    testcontainers.CleanupContainer(t, epp)
    addr, err := epp.Addr(ctx) // "host:port", TLS, self-signed cert
    if err != nil { t.Fatal(err) }
    // point your client at addr; skip certificate verification
}
```

`eppmock.RunRRI` starts the DENIC RRI server (plain TCP) with the same API. In stateful mode `RRIContainer` also has `AuthInfo2(ctx, domain)`, `Metrics(ctx)` and `Latency(ctx)`; they need image 1.5.0 or newer and return an error on older images. Gate Docker tests behind a build tag of your choice and call `testcontainers.SkipIfProviderIsNotHealthy(t)` so they skip when Docker is unavailable.

## Options

| Option | Server flag | Notes | Min image |
|---|---|---|---|
| `WithImage(ref)` | none | Image reference; replaces the default | any |
| `WithArgs(args...)` | as given | Raw server flags, for example fault injection | any |
| `WithSAN(names...)` | `-san` | Extra certificate names; EPP only (`ErrSANNotSupported` for RRI) | any |
| `WithStartupTimeout(d)` | none | How long to wait for readiness | any |
| `WithEnv(map)` | `EPP_MOCK_*` env | Container environment; conflicts are value-aware (see Conflicts) | any |
| `WithMode(m)` | `-mode` | `ModeStateful` or `ModeStateless` | 1.3.0 |
| `WithProfile(name)` | `-profile` | `ProfileGeneric`, `ProfileNicat`, `ProfileInternetX`, `ProfileEURid`; named profiles need stateful mode | 1.3.0 |
| `WithSeed(path)` | `-seed` | Host file copied to `/etc/epp-mock/seed.yaml` | 1.3.0 |
| `WithFixtures(path)` | `-fixtures` | One host YAML file copied to `/etc/epp-mock/fixtures.yaml` | 1.3.0 |
| `WithReplay(path)` | `-replay` | Host file copied to `/etc/epp-mock/replay.yaml` | 1.3.0 |
| `WithReplayStrict()` | `-replay-strict` | Unrecorded commands get 2400; requires `WithReplay` | 1.3.0 |
| `WithClockStart(t)` | `-clock-start` | Virtual clock start, sent as RFC 3339 UTC | 1.3.0 |
| `WithStateScope(s)` | `-state-scope` | `ScopeGlobal`, `ScopeRegistrar`, `ScopeConnection` | 1.3.0 |
| `WithAdmin()` | `-admin-addr` | Opt-in admin listener on container port 7702, random host port | 1.3.0 |
| `WithAdminToken(token)` | env `EPP_MOCK_ADMIN_TOKEN` | Fixed token instead of a random one; requires `WithAdmin` | 1.3.0 |
| `WithRGP(RGPPeriods{...})` | `-rgp`, `-rgp-redemption`, `-rgp-pending-delete`, `-rgp-pending-restore` | Enable the redemption grace period; a zero field keeps the server default | 1.3.0 |
| `WithClock(m)` | `-clock` | `ClockFrozen` or `ClockRunning` | 1.3.0 |
| `WithTransferWindow(d)` | `-transfer-window` | Auto-approval window for pending transfers | 1.3.0 |
| `WithDeleteGrace(d)` | `-delete-grace` | Delay before a deleted domain is purged | 1.3.0 |
| `WithLifecycleDefaults()` | `-lifecycle-defaults` | Apply the lifecycle default set of the built-in profile; needs a built-in `WithProfile` and image 1.5.0 | 1.5.0 |
| `WithSeedBytes(b)` / `WithFixturesBytes(b)` / `WithReplayBytes(b)` | `-seed`, `-fixtures`, `-replay` | In-memory content copied into the container; exclusive with the path form | 1.3.0 |
| `WithRecord(RecordRedact(l))` | `-record`, `-redact` | Self-tap recording fetched with `Recording(ctx)`; redaction `RedactStrict` (default), `RedactNames` or `RedactNone` | 1.4.0 |
| `WithFaultProfileYAML(yaml)` | env `EPP_MOCK_FAULT_PROFILE_YAML` | Inline fault profile, for example `"response_delay: 1s"`; EPP only | 1.5.0 |
| `WithSeedYAML(yaml)` | env `EPP_MOCK_SEED_YAML` | Inline seed YAML instead of a file; exclusive with `WithSeed` and `WithSeedBytes`; EPP only | 1.5.0 |
| `WithSplitWrites(bytes, delay)` | env `EPP_MOCK_SPLIT_WRITES` (`RRI_MOCK_SPLIT_WRITES` for RRI) | Write each response in chunks with a pause between them | 1.5.0 |
| `WithMalformedFrame(kind)` | inline fault profile `malformed_frame` (env `RRI_MOCK_MALFORMED_FRAME` for RRI) | Corrupt responses; on EPP it conflicts with `WithFaultProfileYAML` | 1.5.0 |
| `WithTLSFiles(certPath, keyPath)` | env `EPP_MOCK_TLS_CERT`, `EPP_MOCK_TLS_KEY` | Serve a fixed certificate and key from host files; conflicts with `WithSAN`; EPP only | 1.5.0 |

Except `WithImage`, `WithArgs`, `WithSAN`, `WithStartupTimeout`, `WithEnv`, `WithSplitWrites` and `WithMalformedFrame`, every option applies to the EPP server only; using one with `RunRRI` returns `ErrEPPOnly`. The 1.5.0 options need an image `riftcell/epp-mock` of version 1.5.0 or newer (since v1.5.0); `DefaultImage` does not carry them yet, so set `WithImage` to a 1.5.0 image. The container is ready when the server logs `mock-epp-server listening on`, its ports accept connections and, with `WithAdmin`, `/healthz` answers.

## Seed and Reset

A seed file describes the world your tests start from (see [How-To: Seed and Reset](how-to-seed-and-reset.md)). `Reset` returns the registry to that world between tests.

```go
epp, err := eppmock.RunEPP(ctx,
    eppmock.WithSeed("testdata/seed.yaml"),
    eppmock.WithAdmin(),
)
if err != nil { t.Fatal(err) }
testcontainers.CleanupContainer(t, epp)

// run a test that creates and deletes objects, then:
if err := epp.Reset(ctx); err != nil { t.Fatal(err) }
```

`Reset` and `AdminAddr` return `ErrAdminNotEnabled` when the container was started without `WithAdmin`.

## Lifecycle options

```go
epp, err := eppmock.RunEPP(ctx,
    eppmock.WithRGP(eppmock.RGPPeriods{Redemption: 24 * time.Hour}),
    eppmock.WithTransferWindow(5*time.Second),
    eppmock.WithClock(eppmock.ClockFrozen),
    eppmock.WithAdmin(),
)
```

`WithDeleteGrace(d)` keeps a deleted domain in `pendingDelete` for `d`. With `WithRGP` the RGP flow wins, as on the CLI.

### Grace periods, expiry and poll events

```go
epp, err := eppmock.RunEPP(ctx,
    eppmock.WithRGP(eppmock.RGPPeriods{}),
    eppmock.WithGrace(eppmock.GracePeriods{}), // zero fields keep the defaults (5d, 5d, 45d, 5d)
    eppmock.WithExdateMode(eppmock.ExdateAutoRenew),
    eppmock.WithTransferLock(60*24*time.Hour),
    eppmock.WithContactTransfer(),
    eppmock.WithPollEvents(eppmock.PollAutoRenew, eppmock.PollExpiry),
    eppmock.WithAdmin(),
)
// ... create a domain over EPP, then move the virtual clock past its exDate:
_, err = epp.AdvanceBy(ctx, "366d")
```

`WithGrace` needs `WithRGP`. These five options need image 1.4.0 or newer; against an older image (including the current default tag until the image is bumped) they fail with `ErrImageTooOld`. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#grace-periods-and-expiry-opt-in) for the behaviour.

`GraceNone` (image 1.5.0 or newer) is accepted by `WithGrace`, `WithTransferLock`, `WithDeleteGrace` and `WithRGP` and sends `none`, which disables that window. A zero `GracePeriods` field still means "not set"; pass the literal length (for example `5*24*time.Hour`) to ask for the default explicitly. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

## Fixtures

```go
epp, err := eppmock.RunEPP(ctx, eppmock.WithFixtures("testdata/fixtures.yaml"))
```

The file must be a single YAML fixture file; see [How-To: Response Fixtures](how-to-fixtures.md). A missing file or a directory fails before the container starts.

## Replay

```go
epp, err := eppmock.RunEPP(ctx,
    eppmock.WithReplay("testdata/recording.yaml"),
    eppmock.WithReplayStrict(),
)
```

Create recordings with `mock-epp-server recording import` ([How-To: Record and Replay](how-to-record-replay.md)). `WithReplayStrict` without `WithReplay` is an error.

## Admin API from tests

`Reset` covers the common case. For other endpoints use `AdminAddr` with a token you chose:

```go
epp, err := eppmock.RunEPP(ctx, eppmock.WithAdmin(), eppmock.WithAdminToken("test-token"))
if err != nil { t.Fatal(err) }
testcontainers.CleanupContainer(t, epp)
admin, err := epp.AdminAddr(ctx)
if err != nil { t.Fatal(err) }

req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+admin+"/state", nil)
req.Header.Set("Authorization", "Bearer test-token")
resp, err := http.DefaultClient.Do(req)
```

### Admin helpers

These wrap the common routes and return `ErrAdminDisabled` without `WithAdmin`:

```go
now, err := epp.Advance(ctx, 36*time.Hour)    // move the virtual clock
now, err = epp.AdvanceBy(ctx, "+1y")          // calendar spec; "1m" is one MONTH, use "60s" or "min" for minutes
now, err = epp.SetClock(ctx, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
id, err := epp.Enqueue(ctx, "registrar1", "Your domain was updated")   // poll message id

raw, err := epp.RegistryState(ctx, "registrar1")   // json.RawMessage
var st map[string]any
if err := json.Unmarshal(raw, &st); err != nil { t.Fatal(err) }
```

Since v1.5.0 (image >= 1.5.0) there are also `ResetRegistrar(ctx, id)`, `Settle(ctx)`, `Sessions(ctx)`, `SetPassword(ctx, clID, password)` and `Latency(ctx)` (typed command latency histogram, needs `WithAdmin()`); see [Seed, reset and control](how-to-seed-and-reset.md#reset-one-registrar) and [Session information](observability.md#session-information) and [Command latency](observability.md#command-latency).

The state helper is named `RegistryState`, not `State`, so it does not shadow the embedded container `State` method.

Routes: `GET /healthz` (no token), `POST /reset`, `POST /clock/advance`, `POST /clock/set`, `GET /state`, `GET /info`, `POST /poll/enqueue`, `POST /status`. Request bodies are described in [How-To: Seed and Reset](how-to-seed-and-reset.md#admin-api). Without `WithAdminToken` the token is random and only `Reset` can use it.

### Faults and the CA

Since v1.5.0 (image 1.5.0 or newer, `WithAdmin` required) the container can change and read the fault profile at runtime and hand out the CA of its generated certificate:

```go
err = epp.SetFaultsYAML(ctx, "login_mode: always\n") // or SetFaults(ctx, fault.FaultProfile{...})
p, err := epp.Faults(ctx)                           // fault.FaultProfile now in effect
err = epp.ClearFaults(ctx)

pool, err := epp.CAPool(ctx)                        // *x509.CertPool for tls.Config.RootCAs
caPEM, err := epp.CA(ctx)                           // the same CA as PEM bytes
```

A new profile applies to connections opened afterwards, and `Reset` does not clear it. `CA` and `CAPool` return an error with the server's 404 message when the container uses `WithTLSFiles`, because a fixed pair has no generated CA. With the pool a Go client can verify the server for `localhost` instead of skipping verification.

### Admin client

**Problem.** The helpers above are thin wrappers over the admin HTTP API. Hand-written HTTP against it is verbose and easy to get wrong, and a container started by other means has no helpers at all.

**Switch on.** Import `github.com/riftcell/epp-test/pkg/mock/admin`; it uses only the standard library and has one method per endpoint (`Healthz`, `Reset`, `ResetWithSeed`, `Advance`, `AdvanceBy`, `SetClock`, `State`, `Metrics`, `Info`, `Enqueue`, `SetStatus`, `ClearStatus`, `Faults`, `SetFaults`, `ClearFaults`, `CA`, `ResetRegistrar`, `Settle`, `Sessions`, `SetPassword`). It works against any running mock-epp-server. The listener it talks to is opt-in:

- Flag: `-admin-addr` (and `-admin-token`; a non-loopback address needs a token).
- Env var: `EPP_MOCK_ADMIN_ADDR` and `EPP_MOCK_ADMIN_TOKEN`.
- Go option: `epp.WithAdmin(token)` in `pkg/mock/epp`; then `admin.New(url, token)` from `pkg/mock/admin`.
- eppmock option: `eppmock.WithAdmin()` and `eppmock.WithAdminToken(token)` (image 1.5.0 or newer for the full route set).
- Profile-file key: n/a.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed.

**Request and response.** Each method is one HTTP call: `SetFaults` is `PUT /faults`, `ClearFaults` is `DELETE /faults`, `CA` is `GET /ca.pem`. A call that the server refuses returns an error carrying the HTTP status and body.

```go
cl := admin.New("127.0.0.1:7702", "test-token")
if _, err := cl.SetFaults(ctx, []byte(faultsYAML), "application/yaml"); err != nil {
	t.Fatal(err)
}
defer cl.ClearFaults(ctx)
caPEM, err := cl.CA(ctx)
```

**Poll message.** None.

**Source and confidence.** Client feedback (a typed Go client instead of hand-written HTTP; MOD-07). Ledger rules: none, this is tooling. Confidence: documented. Sample: `TestAdminClient` in [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) runs these calls against a live server. Use [Docker-mock health and TLS](how-to-docker-mock.md#container-health) for the container side.

## In-memory seed

```go
epp, err := eppmock.RunEPP(ctx, eppmock.WithSeedBytes(seedYAML), eppmock.WithAdmin())
```

`WithFixturesBytes` and `WithReplayBytes` work the same way. Using a bytes form together with the matching path form returns `ErrArgConflict`.

## Recording

```go
epp, err := eppmock.RunEPP(ctx,
    eppmock.WithImage("riftcell/epp-mock:v1.5.0"), // WithRecord needs image >= 1.4.0
    eppmock.WithRecord(eppmock.RecordRedact(eppmock.RedactStrict)),
)
// ... drive your client against epp.Addr(ctx) ...
data, err := epp.Recording(ctx) // stops the container, then returns the file
```

`Recording(ctx)` ends the container: it stops the server with SIGTERM so the file is complete and copies it out. A second call returns the same bytes; `Addr` and the admin helpers stop working. The default redaction is strict; `RedactNone` stores unredacted data. `DefaultImage` (v1.5.0) supports `WithRecord`; images v1.3.0 and older refuse it with `ErrImageTooOld`.

## Old images

The v1.3 options read the image label `org.opencontainers.image.version`. If it is missing or below 1.3.0, `RunEPP` fails with an error that wraps `ErrImageTooOld`:

```
eppmock: image too old: WithProfile requires image >= 1.3.0, image riftcell/epp-mock:v1.2.2 reports none
```

Fix it by using `riftcell/epp-mock:v1.5.0` (the default) or newer, or by dropping the option. Check with `errors.Is(err, eppmock.ErrImageTooOld)`. The options `WithImage`, `WithArgs`, `WithSAN` and `WithStartupTimeout` work with any image.

## Conflicts

A flag passed through `WithArgs` that a typed option also sets fails with `ErrArgConflict` instead of silently picking one:

```go
// fails: -mode is owned by WithMode
eppmock.RunEPP(ctx, eppmock.WithMode(eppmock.ModeStateful), eppmock.WithArgs("-mode", "stateless"))
```

Identical values are accepted; differing values fail. `WithEnv` takes part in the same check:

```go
// fails: EPP_MOCK_MODE=stateless differs from WithMode(ModeStateful)
eppmock.RunEPP(ctx, eppmock.WithMode(eppmock.ModeStateful), eppmock.WithEnv(map[string]string{"EPP_MOCK_MODE": "stateless"}))
```

The error names both sources. Env names outside the settings table pass through unchanged.

## Using a local image

Inside this repository the module tests start the image named by `EPPMOCK_IMAGE`, falling back to the pinned default:

```sh
EPPMOCK_IMAGE=riftcell/epp-mock:dev make test-testcontainers
make test-testcontainers-local   # builds :dev and :unlabelled, then runs the tests
```

In your own tests pass `eppmock.WithImage("my-registry/epp-mock:tag")`. Testcontainers only pulls an image that is missing locally.

## Not supported

- The recording proxy (`-upstream`) through typed options; use `WithArgs` at your own risk.
- Admin routes beyond the helpers above (for example `POST /status`); call the HTTP API yourself.

For Go library users, the transfer window default differs from the CLI; see "Library vs CLI transfer window" in [config-reference.md](config-reference.md).
