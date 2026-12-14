# How-To: Response Fixtures

Response fixtures let you override the mock server's answer to specific commands with a canned response, without giving up the stateful core. Use them to test retry logic, lost responses, custom check answers (premium, fee) and per-registrar denials. A fixture is a YAML entry with a `match` block and one or more responses.

Fixtures are one layer in a fixed precedence: `fault -> fixture -> replay -> profile -> core`. Faults run first, then fixtures, then replay recordings (`--replay`), then profiles, then the core command handlers. See also [how-to-record-replay.md](how-to-record-replay.md). See [Precedence and pipeline](#precedence-and-pipeline).

## Quick start

Run the mock with a fixture file:

```bash
mock-epp-server --fixtures fixtures.yaml
# or
EPP_MOCK_FIXTURES=fixtures.yaml mock-epp-server
```

Validate a file without starting a server:

```bash
mock-epp-server fixtures lint fixtures.yaml
docker run --rm -v "$PWD/fx:/fx" riftcell/epp-mock fixtures lint /fx/fixtures.yaml
```

A minimal file: the first two domain creates under `retry-*.example` fail with 2400, then the core answers normally.

```yaml
version: 1
fixtures:
  - name: retry-create
    match:
      command: domain:create
      id: "retry-*.example"
    responses:
      - code: 2400
        msg: "Command failed; try again"
      - code: 2400
```

## File format

```yaml
version: 1
fixtures:
  - name: example
    match:
      command: domain:create
      object: domain
      id: "*.example"
      login: reg-a
      occurrence: 2
      extensions: [urn:ietf:params:xml:ns:fee-0.9]
    effect: core
    respond:
      code: 2400
      msg: "Command failed"
      delay: 100ms
```

| Key | Where | Meaning |
|---|---|---|
| `version` | file | Required, must be `1`. |
| `fixtures` | file | List of fixtures; must not be empty. |
| `name` | fixture | Required, unique. Used in logs and lint messages. |
| `match` | fixture | Matching keys, all optional and ANDed. See [Matching](#matching). |
| `effect` | fixture | `core` or absent. See [State effects](#state-effects). |
| `respond` | fixture | A single response served on every match. |
| `responses` | fixture | A sequence: step N answers the N-th match, then the request falls through to the core. |
| `command`, `object`, `id`, `login`, `occurrence`, `extensions` | match | The matching keys. |
| `code`, `msg`, `resData`, `extension` | response | Shorthand response. |
| `xml` | response | A full `<epp>` document. |
| `file` | response | Path to a file holding a full `<epp>` document. |
| `delay` | response | Go duration (for example `250ms`), zero or more. |

Each fixture has exactly one of `respond` or `responses`. Unknown keys are errors and are reported with the file and line.

## Matching

All match keys are optional and ANDed. Fixtures are tried in file order and the first match wins.

- `command` is the namespace-classified name: `domain:create`, `contact:info`, `host:check`, ..., `poll`. It does not depend on the XML prefix. `path.Match` globs work: `domain:*`, `*:create`. `hello`, `login` and `logout` cannot be targeted.
- `object` is `domain`, `contact` or `host`.
- `id` is a `path.Match` glob (`*`, `?`, `[a-z]`) on the domain or host name, or the contact id. For a check command it matches if any of the checked names matches.
- `login` is the session clID. It never matches in stateless mode, where there is no session.
- `occurrence` is 1-based: the N-th request whose other keys match.
- `extensions` is a list of namespace URIs that must all be present in the request's extension element.

### Counting

Every fixture whose other keys match counts the request, whichever fixture wins. Consider:

```yaml
version: 1
fixtures:
  - name: F1
    match:
      command: domain:create
      id: a.example
    respond:
      code: 2302
  - name: F2
    match:
      command: domain:create
      occurrence: 2
    respond:
      code: 2400
```

If the client creates `a.example` and then `b.example`, F1 answers the first request. F2 also counted that request, so the second create is F2's occurrence 2 and F2 answers `b.example` with 2400. A client creating `a.example` twice gets 2302 both times, because F1 wins first in file order.

## Sequences and occurrence

A `responses:` list answers the N-th match with step N. After the last step the fixture is exhausted and requests fall through to the next fixture or the core. To repeat a response forever use `respond:`; to repeat it a few times, write the step several times.

Counters are kept per fixture and per state scope: one global counter in global scope, one per clID with `--state-scope registrar`, one per connection with `--state-scope connection`, and one in stateless mode. Parallel CI jobs that use separate registrars or connections therefore do not consume each other's steps.

`occurrence` cannot be combined with a multi-step `responses:` sequence; lint rejects it. Use `occurrence` with `respond:` or a single step.

## Responses

A response has exactly one of three forms:

- Shorthand: `code` plus optional `msg`, `resData` and `extension`. The server builds the full `<epp>` document, stamps clTRID and svTRID, and adds the msgQ piggyback if enabled. `resData` and `extension` are XML fragments placed inside those elements.
- `xml`: a complete `<epp>` document.
- `file`: a path to a document, relative to the fixture file (absolute paths are allowed). Not available with `WithFixturesYAML`.

`delay` waits before the response is written.

Raw bodies (`xml`, `file`) are sent verbatim and are never rewritten: the trID appears only where you put placeholders. Lint warns when a raw body contains `<trID>` but no `{{clTRID}}` or `{{svTRID}}`. A raw body without `{{svTRID}}` consumes no svTRID.

A partial snippet using `file:`:

```yaml
    respond:
      file: bodies/custom-check.xml
```

## Templates

Shorthand fields and raw bodies are Go templates with exactly these functions:

| Expression | Value |
|---|---|
| `{{clTRID}}` | The request's clTRID. |
| `{{svTRID}}` | A server transaction id, the same value everywhere within one response. |
| `{{now}}` | The virtual clock time, UTC, RFC 3339. |
| `{{req "field"}}` | A request field. |

`{{req "field"}}` accepts: `id`, `name`, `clID`, `clTRID`, `command`, `object`, `transferOp`, `pollOp`, `msgID`. For a check, `id` is the first name. All output is XML-escaped. Anything else (`{{.X}}`, `if`, `range`) is rejected at load time.

Always quote or block-scalar template expressions. An unquoted `msg: {{clTRID}}` is a YAML map and fails to load:

```yaml
    respond:
      code: 2400
      msg: {{clTRID}}
```

The working form:

```yaml
version: 1
fixtures:
  - name: quoted-template
    match:
      command: domain:info
    respond:
      code: 2400
      msg: "failed, ref {{clTRID}} for {{req \"id\"}}"
```

## State effects

By default a fixture never invokes the core: the response is sent and no state changes. With `effect: core` the real core command runs first (state changes exactly as the core decides, including a poll ack dequeue) and then the fixture response is sent instead of the core's.

This models a lost response: the client sees 2400, but the domain really was created.

```yaml
version: 1
fixtures:
  - name: lost-create-response
    match:
      command: domain:create
      id: "lost-*.example"
    effect: core
    respond:
      code: 2400
```

If the core rejects the command, the fixture response is still sent and the log says `fixture <name>: effect skipped (<code>)`.

`effect: core` is not available in stateless mode: the server fails at startup with an `ErrFixtureEffectStateless` error.

## Precedence and pipeline

The precedence is `fault -> fixture -> replay -> profile -> core`. The stateful pipeline, in order:

1. Input guards (frame size, DOCTYPE and nesting checks).
2. Fault preOp: delay and disconnect.
3. Session, login and services guards.
4. Check limits.
5. Fault mismatch.
6. Fixtures.
6b. Replay fixtures (`--replay`), after your fixtures.
7. Poll and object core.

Faults come first, so a fault delay or disconnect applies even when a fixture matches, and a mismatch fault beats a fixture on the same command. `hello`, `login` and `logout` are owned by the core and never reach fixtures. `--fault-mismatch poll` has never affected poll, so poll fixtures still apply under it.

If rendering a fixture fails (for example a template error at runtime), the server logs it and falls through to the core; the effect does not run.

In stateless mode fixtures match classified commands only (no hello, login, logout, legacy or unclassifiable frames), matching and responses only. When nothing matches, the bytes are identical to v1.2.2.

Registry profiles (`--profile`) sit between the fixture layer and the core. A matching fixture always wins over a profile answer. See [profiles/README.md](profiles/README.md).

### Pinning InterNetX fee prices

`--profile internetx` answers `fee:check` from placeholder prices (the ledger marks them as guesses). To pin exact prices for a name, add a fixture. `extensions: [urn:ietf:params:xml:ns:epp:fee-1.0]` makes it match only checks that ask for fees; plain checks keep the core answer.

```yaml
# Pin exact InterNetX fee prices for one name with a Phase 14 fixture (fault -> fixture -> replay -> profile -> core).
# Without it, --profile internetx answers fee:check from placeholder prices (ledger rules at confidence guess).
version: 1
fixtures:
  - name: fee-example-com
    match:
      command: domain:check
      id: example.com
      extensions: [urn:ietf:params:xml:ns:epp:fee-1.0]
    respond:
      code: 1000
      resData: <domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:cd><domain:name avail="1">example.com</domain:name></domain:cd></domain:chkData>
      extension: <fee:chkData xmlns:fee="urn:ietf:params:xml:ns:epp:fee-1.0"><fee:currency>EUR</fee:currency><fee:cd avail="1"><fee:objID>example.com</fee:objID><fee:command name="create"><fee:period unit="y">1</fee:period><fee:fee>8.49</fee:fee></fee:command></fee:cd></fee:chkData>
```

The same file is at [examples/fixtures-internetx-fee.yaml](examples/fixtures-internetx-fee.yaml) and is lint-tested. Start the server with `--profile internetx --fixtures fixtures-internetx-fee.yaml`.

## Lint and startup listing

`mock-epp-server fixtures lint <file>` runs the same validator as server startup. Exit codes: 0 valid (warnings allowed), 1 errors, 2 usage. Sample output:

```text
fx.yaml: ok (2 fixtures)
  fixture "a": command=domain:create object=- id=- login=- occurrence=- extensions=0 responses=1 (repeat) effect=none
  fixture "b": command=domain:create object=- id=- login=- occurrence=- extensions=0 responses=2 (sequence) effect=none
```

Problems are printed one per line, all together:

```text
warning: fx.yaml:8: fixture "b": response 2: raw body has <trID> but no {{clTRID}} or {{svTRID}}; it is sent verbatim
error: fx.yaml:8: fixture "b": occurrence cannot be combined with a multi-step responses sequence
1 error
```

At startup, `--fixtures <path>` (flag over `EPP_MOCK_FIXTURES` over the default of none) loads the file. A missing or invalid file fails startup and lists every problem. On success the server logs:

```text
mock-epp-server: fixtures=fixtures.yaml (2 loaded)
mock-epp-server:   fixture "retry-create": command=domain:create ...
```

Each served fixture response logs `epp <- <command> fixture=<name> step=<n>`.

## Reset

`Reset`, `ResetWithSeed` and `POST /reset` zero every fixture occurrence and sequence counter, so sequences start again at step 1. The fixture set is fixed at startup; there is no reload.

## In-process Go tests

```go
srv := epp.NewSimServer(t, epp.WithFixturesYAML([]byte(`
version: 1
fixtures:
  - name: retry-create
    match:
      command: domain:create
    responses:
      - code: 2400
      - code: 2400
`)))
```

Or load from a file, where `file:` bodies resolve relative to it:

```go
srv := epp.NewSimServer(t, epp.WithFixturesFile("testdata/fixtures.yaml"))
```

Warnings are logged; errors fail the test with every problem listed.

## Examples

The file [cmd/mock-epp-server/testdata/fixtures-example.yaml](../cmd/mock-epp-server/testdata/fixtures-example.yaml) covers four use cases: a retry sequence, a lost response, a premium check answer and a per-registrar denial.

```yaml
version: 1
fixtures:
  # 1. Retry logic: the first two matching creates fail with 2400, then the core answers.
  - name: retry-create
    match:
      command: domain:create
      id: "retry-*.example"
    responses:
      - code: 2400
        msg: "Command failed; try again"
      - code: 2400

  # 2. Lost response: the create really happens (effect: core) but the client sees 2400.
  - name: lost-create-response
    match:
      command: domain:create
      id: "lost-*.example"
    effect: core
    respond:
      code: 2400

  # 3. Premium check: a fee extension in the request gets a custom check answer.
  - name: premium-check
    match:
      command: domain:check
      id: "*.premium.example"
      extensions: [urn:ietf:params:xml:ns:fee-0.9]
    respond:
      code: 1000
      resData: |
        <domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:cd><domain:name avail="0">{{req "id"}}</domain:name><domain:reason>premium</domain:reason></domain:cd></domain:chkData>

  # 4. Per-registrar denial: every domain command from session reg-b is refused.
  - name: reg-b-denied
    match:
      command: "domain:*"
      login: reg-b
    respond:
      code: 2201
      msg: "Authorization error for {{req \"clID\"}}"
```

## From Go tests (Testcontainers)

`--fixtures` takes ONE YAML file (a single YAML file, not a directory or a list); `eppmock.WithFixtures` has the same rule. The module copies the host file to `/etc/epp-mock/fixtures.yaml` and passes `--fixtures` for you:

```go
epp, err := eppmock.RunEPP(ctx, eppmock.WithFixtures("testdata/fixtures.yaml"))
if err != nil { t.Fatal(err) }
testcontainers.CleanupContainer(t, epp)
```

Put all fixtures for a test in that one file. Lint it first with `mock-epp-server fixtures lint testdata/fixtures.yaml`.
