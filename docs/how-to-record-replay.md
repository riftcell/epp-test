# How-To: Record and Replay

## What it is

Record and replay turns real (or mock) EPP sessions into redacted YAML recordings, and serves a recording back from `mock-epp-server` so tests run offline against registry-realistic answers.

```
source (wire log, adapter tap, mock self-tap) -> recording (redacted YAML) -> replay (response fixtures)
```

Replay has one code path: `--replay` compiles the recording into a fixture set that is appended after your own `--fixtures`, so counters, Reset and first-match precedence behave exactly as described in [how-to-fixtures.md](how-to-fixtures.md).

## Safety first

Read [SECURITY.md](../SECURITY.md#recording-and-replay) before recording. Record only against OT&E or sandbox environments, never production. Recordings are sensitive even after redaction.

## Recording format

A recording is one YAML document. Header keys: `version`, `started`, `source` (`import`, `mock-tap`, `adapter-tap` or `proxy`), `tool`, `redacted`, `redaction` (`strict`, `names` or `none`), `pseudonymised`, `ext_uris`. Each exchange has `seq`, `command`, `id`, `id_redacted`, `request` and `response`.

```yaml
version: 1
started: "2026-01-01T00:00:00Z"
source: import
tool: mock-epp-server recording import
redacted: true
redaction: strict
pseudonymised: [contact_id]
exchanges:
  - seq: 1
    command: domain:info
    id: example.com
    request: |
      <?xml version="1.0" encoding="UTF-8"?>
      <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><info><domain:info xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:info></info><clTRID>ABC-1</clTRID></command></epp>
    response: |
      <?xml version="1.0" encoding="UTF-8"?>
      <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>Command completed successfully</msg></result><resData><domain:infData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:roid>d1-EXAMPLE</domain:roid><domain:status s="ok"/><domain:crDate>2026-01-01T00:00:00Z</domain:crDate></domain:infData></resData><trID><clTRID>ABC-1</clTRID><svTRID>srv-1</svTRID></trID></response></epp>
  - seq: 2
    command: contact:info
    id: c-1
    id_redacted: true
    request: |
      <?xml version="1.0" encoding="UTF-8"?>
      <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><info><contact:info xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>c-1</contact:id></contact:info></info><clTRID>ABC-2</clTRID></command></epp>
    response: |
      <?xml version="1.0" encoding="UTF-8"?>
      <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>Command completed successfully</msg></result><resData><contact:infData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>c-1</contact:id><contact:roid>c1-EXAMPLE</contact:roid><contact:status s="ok"/><contact:postalInfo type="int"><contact:name>Person 1</contact:name></contact:postalInfo><contact:voice>+1.5550000001</contact:voice><contact:email>user1@example.invalid</contact:email></contact:infData></resData><trID><clTRID>ABC-2</clTRID><svTRID>srv-2</svTRID></trID></response></epp>
  - seq: 3
    command: poll:req
    request: |
      <?xml version="1.0" encoding="UTF-8"?>
      <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="req"/><clTRID>ABC-3</clTRID></command></epp>
    response: |
      <?xml version="1.0" encoding="UTF-8"?>
      <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1300"><msg>Command completed successfully; no messages</msg></result><trID><clTRID>ABC-3</clTRID><svTRID>srv-3</svTRID></trID></response></epp>
```

Redaction levels:

| Level | What is kept |
|---|---|
| `strict` (default) | Allow-list only. Credentials and personal data are redacted; domain and host names, IPs are kept as recorded |
| `names` | Everything strict does, plus domain names, host names and IPs are pseudonymised (`d<N>.example.<tld>`, `h<N>.example.<tld>`, `192.0.2.N` / `2001:db8::N`) |
| `none` | Everything except login frames, unredacted; header says `redacted: false` |

Data classes become: passwords and authInfo `REDACTED-N`, emails `userN@example.invalid`, phones `+1.555NNNNNNN`, person and organisation names `Person N`, contact ids `c-N`, registrar ids `r-N`, and, at the `names` level only, domains `d<N>.example.<tld>`, hosts `h<N>.example.<tld>` and addresses `192.0.2.N` / `2001:db8::N`. Elements in an unknown namespace become `REDACTED` and a warning is printed. Login frames are never stored. The greeting is not stored; only its extension URIs go into `ext_uris`.

## Importing a client wire log

```
mock-epp-server recording import [--format auto|frames|xml|pcap] [--redact strict|names|none] [--strip-prefix REGEXP] [--port N]... [--force] -o <out.yaml> <in|->
```

- `frames` is raw RFC 5734 framing (4-byte length header, then XML).
- `xml` is a text log with one XML document per message, request then response.
- `auto` (default) picks `frames` when the input starts with a plausible length header followed by `<`, otherwise `xml`.
- `--strip-prefix` removes a regexp from every line of an xml log, for example a timestamp prefix: `--strip-prefix '^\d{4}-\d{2}-\d{2} [0-9:.]+ '`.
- Unpaired or garbled documents are skipped and reported as `diagnostic:` lines on stderr.
- `-` reads standard input. An existing output file is refused unless `--force` is given. The file is written with mode 0600.

On success one summary line is printed, for example `imported 12 exchanges, dropped 1 login, skipped 0 (unpaired/garbled), 0 redaction failures`.

## Importing a pcap capture

```sh
mock-epp-server recording import --format pcap -o out.yaml capture.pcap
tcpdump -s 0 -w - 'tcp port 700' | mock-epp-server recording import -o out.yaml -
```

The importer rebuilds the TCP streams of a plaintext capture, extracts the EPP frames and pairs requests with responses exactly as for the other imports.

- Inputs: pcap (little or big endian, microsecond or nanosecond) and pcapng, including captures with several interfaces. Link types: Ethernet (including 802.1Q), Linux SLL and SLL2, loopback (Null and Loop) and raw IP. IPv4 and IPv6.
- `--format auto` detects a capture by its magic number, so `--format pcap` is only needed to force it.
- `--port N` keeps only TCP flows with port N on either endpoint. It is repeatable. Without it, flows are found by content, so EPP on any port is picked up.
- All EPP flows are merged in capture-time order; each flow is paired on its own, so interleaved sessions do not mix.
- Partial captures work: damaged frames are dropped with a `diagnostic:` line, and the exit code is 0 when at least one exchange was imported.
- If the capture was cut by a snaplen, a note says to re-capture with `-s 0`.
- IP fragments are skipped and reported. Gzip-compressed captures are rejected; gunzip them first.
- TLS captures are rejected with exit 1 and a pointer to proxy mode with `--record`, which records the decrypted session.
- Credentials are redacted exactly as for the other imports, and login frames are dropped.
- Memory is bounded for hostile input: 256 MiB of input, 1 MiB per frame, 4096 flows and 5,000,000 packets.

stderr shows one line per flow, then the usual summary line:

```text
flow 1: 10.0.0.1:50000 -> 10.0.0.2:700: imported, 12 exchanges
imported 12 exchanges, dropped 1 login, skipped 0 (unpaired/garbled), 0 redaction failures
```

Exit codes: 0 when at least one exchange was imported, 1 when none were or on a read error, 2 on a usage error.

## Linting recordings

```
mock-epp-server recording lint <file>
```

Exit 0 means clean, 1 means findings or a parse error, 2 means a usage error. The rules:

| Rule | Catches |
|---|---|
| `header-unredacted` | `redacted: false` or `redaction: none` |
| `login-frame` | a stored login command or response |
| `pw-not-redacted` | a `pw`, `newPW` or `authInfo` value that is not `REDACTED-N` |
| `email-not-synthetic` | an email that is not synthetic |
| `phone-not-synthetic` | a phone that is not `+1.555...` |
| `unknown-ns-text` | text in an unknown namespace that was not redacted |
| `name-not-mapped` | an object name that was not mapped at the chosen level |
| `pem-block` | a PEM block |
| `bearer-token` | a bearer token |
| `unparseable` | a document that is not well-formed XML |

CI snippet:

```
for f in testdata/recordings/*.yaml; do mock-epp-server recording lint "$f"; done
```

At `--replay` startup the same findings only warn, and a `redacted: false` file warns loudly and still runs.

## Recording from the Go adapter

```go
f, err := record.CreateFile("session.yaml", false) // mode 0600, refuses an existing file
if err != nil {
	log.Fatal(err)
}
adapter, err := epp.NewGenericEPPAdapter("internetx", cfg, epp.WithWireLog(f, record.LevelStrict))
if err != nil {
	log.Fatal(err)
}
defer adapter.FinishWireLog()
```

`WithWireLog` taps the adapter's connection and writes redacted exchanges through the same writer the importer uses. `FinishWireLog` flushes and closes the recording.

## Recording the mock itself

```
mock-epp-server --record out.yaml [--redact strict|names|none]
```

`--record` (`EPP_MOCK_RECORD`) is a self-tap: every exchange the mock serves is recorded to a 0600 file, and an existing file is refused. `--redact` (`EPP_MOCK_REDACT`, default `strict`) sets the level; without `--record` it only warns. The usual workflow is to run a stateful session once with `--record`, then replay it statelessly. The recording header `started` is the virtual `--clock-start`, so the replayed date shift is zero.

## Recording through the proxy

```
mock-epp-server --record out.yaml --upstream ote.registry.example:700 \
  --upstream-cert client.pem --upstream-key client.key [--upstream-ca ca.pem]
```

Point your client at the mock (loopback, self-signed certificate) instead of the registry. The proxy relays every frame to the fixed upstream over verified TLS, passes the login through unrecorded and records every other exchange redacted. Login credentials are never stored or logged. The registrar client certificate is given to the proxy with `--upstream-cert`/`--upstream-key` because the proxy terminates your client's TLS.

Docker (the image sets `EPP_MOCK_ADDR=0.0.0.0:7700`, so the non-loopback flag is required; publish only to localhost):

```
docker run --rm -p 127.0.0.1:7700:7700 -v "$PWD:/rec" \
  -e EPP_MOCK_UPSTREAM=ote.registry.example:700 \
  -e EPP_MOCK_UPSTREAM_CERT=/rec/client.pem -e EPP_MOCK_UPSTREAM_KEY=/rec/client.key \
  epp-mock --record /rec/out.yaml --allow-nonloopback-proxy
```

`--upstream` needs `--record` and cannot be combined with `--fixtures`, `--replay`, `--replay-strict`, `--seed`, a non-generic `--profile`, `--fault-profile` or fault flags, `--admin-addr`, `--mode` (stateful or stateless) or any other simulator-only flag (`--state-scope`, `--clock*`, `--admin-token`, `--transfer-window`, `--rgp*`, `--poll-piggyback`, `--rand-seed`, `--delete-grace`, `--max-*`, `--auth*`, `--strict-services`); settings supplied only through `EPP_MOCK_*` env vars log a warning and are ignored. All conflicts are listed at once and the exit code is 2. See the [proxy trust model](../SECURITY.md#recording-proxy-trust-model).

## Replaying

```
mock-epp-server --replay rec.yaml [--replay-strict]
```

Environment variables: `EPP_MOCK_REPLAY`, `EPP_MOCK_REPLAY_STRICT`. In Go use `pkg/mock/epp.WithReplayFile(path)` and `WithReplayStrict()`.

- Dates in recorded responses are shifted by (virtual clock start minus recording start).
- Transaction ids are restamped: the response carries the live `clTRID` and a fresh `svTRID`.
- Exchanges with the same key are served in order; the last one repeats.
- Without `--replay-strict`, a miss falls through to the profile and core.
- With `--replay-strict` (requires `--replay`), a miss answers 2400 `replay: no recorded response for <command> <id>` and the session stays open.
- Reset restarts every sequence.
- Replay is pure: it never mutates the object store. Add a seed if a later core command needs state.
- Combine with `--fixtures`: your fixtures win, then the recording.

## Precedence

`fault -> fixtures -> replay -> profile -> core`

- Faults run first, so a fault delay, disconnect or mismatch applies even when a recording matches.
- User fixtures come before replay, so you can pin one answer over a recorded one.
- Replay comes before profiles, so recorded registry behaviour beats profile guesses.
- Profiles and the core only see what replay did not answer.

## Decisions and limitations

User-confirmed decisions:

- UD-01: pseudonymised ids cannot be matched back to live ids, so those exchanges use command-only keys, served in order.
- UD-02: `poll req` and `poll ack` share one ordered sequence.
- UD-03: the `names` level pseudonymises and keys domains on the last two labels. There is no public-suffix list, so `foo.co.uk` and `bar.co.uk` share `co.uk`.

Current defaults (research assumptions, not yet user-confirmed):

- A-04: CRLF is normalised to LF in stored documents.
- A-06: unmodelled third-party extension elements are fail-closed `REDACTED`.
- A-07: greeting and hello are not stored, only `ext_uris`.

Other limits: legacy (unclassifiable) frames are never matched by strict mode. TLS decryption in pcap import is out of scope; the importer needs plaintext EPP.

## From Go tests (Testcontainers)

`eppmock.WithReplay` copies one recording file to `/etc/epp-mock/replay.yaml` and passes `--replay`; `WithReplayStrict` adds `--replay-strict` and requires `WithReplay`:

```go
epp, err := eppmock.RunEPP(ctx,
	eppmock.WithReplay("testdata/recording.yaml"),
	eppmock.WithReplayStrict(),
)
if err != nil { t.Fatal(err) }
testcontainers.CleanupContainer(t, epp)
```

Recording through the module is unsupported (there is no option for `--record` or `--upstream`). You can pass the flags with `WithArgs` at your own risk; the module does not map the recording file back to the host.
