# How-To: Testcontainers (Go)

The nested Go module `github.com/riftcell/epp-test/testcontainers/eppmock` starts the `riftcell/epp-mock` image from Go tests with [Testcontainers](https://golang.testcontainers.org/). It needs Docker. For clients in other languages see [How-To: Docker Mock](how-to-docker-mock.md).

## Install

```sh
go get github.com/riftcell/epp-test/testcontainers/eppmock@v0.2.0
```

The module is separate from the root module, so the root module has no Docker dependencies. Version v0.2.0 defaults to `riftcell/epp-mock:v1.3.0`.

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

`eppmock.RunRRI` starts the DENIC RRI server (plain TCP) with the same API. Gate Docker tests behind a build tag of your choice and call `testcontainers.SkipIfProviderIsNotHealthy(t)` so they skip when Docker is unavailable.

## Options

| Option | Server flag | Notes | Min image |
|---|---|---|---|
| `WithImage(ref)` | none | Image reference; replaces the default | any |
| `WithArgs(args...)` | as given | Raw server flags, for example fault injection | any |
| `WithSAN(names...)` | `-san` | Extra certificate names; EPP only (`ErrSANNotSupported` for RRI) | any |
| `WithStartupTimeout(d)` | none | How long to wait for readiness | any |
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

Except `WithImage`, `WithArgs`, `WithSAN` and `WithStartupTimeout`, every option applies to the EPP server only; using one with `RunRRI` returns `ErrEPPOnly`. The container is ready when the server logs `mock-epp-server listening on`, its ports accept connections and, with `WithAdmin`, `/healthz` answers.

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

Routes: `GET /healthz` (no token), `POST /reset`, `POST /clock/advance`, `POST /clock/set`, `GET /state`, `GET /info`, `POST /poll/enqueue`, `POST /status`. Request bodies are described in [How-To: Seed and Reset](how-to-seed-and-reset.md#admin-api). Without `WithAdminToken` the token is random and only `Reset` can use it.

## Old images

The v1.3 options read the image label `org.opencontainers.image.version`. If it is missing or below 1.3.0, `RunEPP` fails with an error that wraps `ErrImageTooOld`:

```
eppmock: image too old: WithProfile requires image >= 1.3.0, image riftcell/epp-mock:v1.2.2 reports none
```

Fix it by using `riftcell/epp-mock:v1.3.0` (the default) or newer, or by dropping the option. Check with `errors.Is(err, eppmock.ErrImageTooOld)`. The options `WithImage`, `WithArgs`, `WithSAN` and `WithStartupTimeout` work with any image.

## Conflicts

A flag passed through `WithArgs` that a typed option also sets fails with `ErrArgConflict` instead of silently picking one:

```go
// fails: -mode is owned by WithMode
eppmock.RunEPP(ctx, eppmock.WithMode(eppmock.ModeStateful), eppmock.WithArgs("-mode", "stateless"))
```

Use one or the other.

## Using a local image

Inside this repository the module tests start the image named by `EPPMOCK_IMAGE`, falling back to the pinned default:

```sh
EPPMOCK_IMAGE=riftcell/epp-mock:dev make test-testcontainers
make test-testcontainers-local   # builds :dev and :unlabelled, then runs the tests
```

In your own tests pass `eppmock.WithImage("my-registry/epp-mock:tag")`. Testcontainers only pulls an image that is missing locally.

## Not supported

- The recording proxy (`-record`, `-upstream`) through typed options; use `WithArgs` at your own risk.
- Passing file contents as bytes; seed, fixtures and replay take host paths.
- Admin helpers beyond `Reset` and `AdminAddr`; call the HTTP API yourself.
