# How to validate EPP frames against the XSD schemas

This page covers the XSD validation switches of the mock server and the Go client: how to have the mock refuse a schema-invalid request with 2001, how to check the mock's own replies, how to load extra schemas, and how the Go client and the scenario runner validate.

## The problem

Before this feature the mock accepted any request it could parse. A client that sent a schema-invalid frame (an empty host name, a facet violation, children in the wrong order) got a success reply, and the bug only showed up at a real registry, which does validate. Likewise nothing checked that the mock's own replies were schema-valid, so a wrong core namespace could ship unnoticed.

With validation on, the mock answers a schema-invalid request the way a registry does: result 2001 "Command syntax error" with an `extValue` naming the offending element.

Everything is off by default. With no switch set the wire bytes are the ones of v1.4.

This feature does not need `--lifecycle-defaults`; it works in every mode and with every profile.

## Switches

| What | CLI flag | Environment variable | Go option on the in-process mock (`epp.With...`) | `eppmock` option (image 1.5.0 or later) | Default |
|---|---|---|---|---|---|
| Check every generated response and log, count and report failures. Wire bytes never change. | `--validate-responses` | `EPP_MOCK_VALIDATE_RESPONSES` | `WithValidateResponses(tb)` | `WithValidateResponses` | off |
| Also check replayed and fixture responses (needs `--validate-responses`) | `--validate-responses-include-replay` | `EPP_MOCK_VALIDATE_RESPONSES_INCLUDE_REPLAY` | `WithValidateReplayedResponses()` | `WithValidateReplayedResponses` | off |
| Check every request: `off`, `warn` (log and count, processing continues unchanged) or `reject` (answer 2001) | `--validate-requests off\|warn\|reject` | `EPP_MOCK_VALIDATE_REQUESTS` | `WithValidateRequests("reject")` | `WithValidateRequests` | `off` |
| Load extra schemas from a directory | `--xsd-dir DIR` | `EPP_MOCK_XSD_DIR` | `WithXSDDir(dir)` | `WithXSDDir` | none |

Client side (Go code and scenarios):

| What | Setting |
|---|---|
| Validate the frames your Go client sends and receives | `epp.WithValidation(registrar.Validation{Requests: ..., Responses: ...})`. The zero value means `warn` in both directions. Modes are `registrar.ValidateOff`, `ValidateWarn`, `ValidateReject`. |
| Receive warn-mode violations | `epp.WithOnSchemaWarning(func(*registrar.SchemaError))`. The default logs them. |
| Error returned in reject mode | `*registrar.SchemaError` (fields `Direction`, `Namespace`, `Element`, `Reason`). It is distinct from `*registrar.EPPError`, which carries a server result code. |
| Scenario YAML | `validate: warn` (both directions) or `validate: {requests: reject, responses: warn}`, with a per-registrar override such as `overrides: {nicat: {validate: off}}`. See [how-to-domains.md](how-to-domains.md#schema-validation). |

Known gap: the Go client's `WithValidation` validates against the embedded schemas only. It does not load the extra schemas of `--xsd-dir`; that directory applies to the mock server.

## What is validated

- Nine embedded schemas: the seven IANA schemas (RFC 5730 `epp-1.0`, `eppcom-1.0`, RFC 5731 `domain-1.0`, RFC 5733 `contact-1.0`, RFC 5732 `host-1.0`, RFC 3915 `rgp-1.0`, RFC 5910 `secDNS-1.1`), the fee extension `fee-1.0` (RFC 8748) and the InterNetX `domainrobot` extension.
- A namespace without a loaded schema (for example a registry's own extension) is skipped, not failed. The mock logs one warning per namespace per process. Load the schema with `--xsd-dir` to have it checked strictly.
- Elements in a known namespace stay strict even when an unknown extension sits next to them.
- A file in `--xsd-dir` whose `targetNamespace` equals a bundled schema's replaces that schema (the startup log lists each override). A file with the same name as a bundled one wins by name.
- Replayed and fixture responses are excluded unless you add `--validate-responses-include-replay`: they are recordings, not output of the mock.
- Replay mode never validates requests.
- Replies before login (including the reply to a login frame itself) are generic: they carry no `extValue`.
- A response to a request that is itself schema-invalid is not checked, because it can echo client data (for example a two-character `clTRID`).
- Secret values (`pw`, `authInfo`) are redacted from every issue text, log line and metric.

## Request and response

**Problem.** A client that sends a schema-invalid frame gets a success reply from the mock, and the bug only shows at a real registry, which does validate. With request rejection on, the mock answers such a frame the way a registry does.

**Switch on.** Request rejection is the `reject` mode of `--validate-requests`; the response check and extra schemas have their own settings (see [Switches](#switches)).

- Flag: `--validate-requests=off|warn|reject`, `--validate-responses`, `--validate-responses-include-replay`, `--xsd-dir`.
- Env var: `EPP_MOCK_VALIDATE_REQUESTS`, `EPP_MOCK_VALIDATE_RESPONSES`, `EPP_MOCK_XSD_DIR`.
- Go option: `epp.WithValidateRequests("reject")`, `epp.WithValidateResponses(tb)` and `epp.WithXSDDir(dir)` in `pkg/mock/epp`.
- eppmock option: the same names on `eppmock` (`eppmock.WithValidateRequests` and so on, image 1.5.0 or newer).
- Profile-file key: n/a.

```bash
mock-epp-server --validate-requests=reject
```

or, in Go:

```go
sim := eppmock.NewSimServer(t, eppmock.WithValidateRequests("reject"))
```

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed; validation works in every mode and with every profile, and is off by default.

**Request and response.** A `host:create` with an empty name is not schema-valid, because `host:name` has a minimum length of 1:

```xml
<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><host:create xmlns:host="urn:ietf:params:xml:ns:host-1.0"><host:name></host:name></host:create></create><clTRID>XSD-1</clTRID></command></epp>
```

The mock answers, after login (exact bytes from the sample test):

```xml
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="2001"><msg>Command syntax error</msg><extValue><value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:undef>name</epp:undef></value><reason>name line 1: value &#34;&#34; has length 0, below the minimum 1</reason></extValue></result><trID><clTRID>XSD-1</clTRID><svTRID>mock-2</svTRID></trID></response></epp>
```

The `value` is the local name of the offending element and `reason` says what is wrong and where. The session stays open, the rejected frame never reaches the fault engine, and the registry is unchanged. In `warn` mode the frame is processed as in `off`, and only the log and the metric record the violation.

The Go client can refuse the frame before it is sent:

```go
a, _ := epp.NewGenericEPPAdapter("generic", cfg,
    epp.WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
_, err := a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "schema-test.example", Period: 999})
var se *registrar.SchemaError
errors.As(err, &se) // se.Direction == "request"; nothing was written to the connection
```

**Poll message.** None.

**Source and confidence.** Result 2001 with `extValue` is RFC 5730 section 3; the schemas are the IANA registry copies, so the confidence is `documented`. No ledger rule applies, this is not registry-specific behaviour. Samples: `TestMockRejectsSchemaInvalidRequest` and `TestClientRefusesSchemaInvalidRequest` in [`examples/xsd/reject_invalid_request_test.go`](../examples/xsd/reject_invalid_request_test.go).

## Metrics

`epp_mock_xsd_failures_total{direction,outcome}` counts failures. Requests count as `outcome="warn"` or `outcome="reject"`, generated responses as `outcome="logged"`. The series is exported only when a validation option is on, so a default start exports exactly the v1.4 series. See [observability.md](observability.md).

## Exit codes

A bad `--validate-requests` value (flag or environment), an unparsable `EPP_MOCK_VALIDATE_RESPONSES` value, `--validate-responses-include-replay` without `--validate-responses`, a missing `--xsd-dir` directory and a schema in it that will not load all exit with code 2. The message names the file that failed. `--xsd-dir` without any validation option logs a notice and continues.

## CI

`make test-xsd` validates every golden transcript, the poll payloads (`trnData`, `panData`, rgp and secDNS replies) in every profile and both poll formats, and every frame the conformance sweep generates, against the core schemas. It needs no `xmllint`. A wrong core namespace fails the build.

## Source and confidence

- RFC 5730 section 3 defines the result `extValue` used by the 2001 reply; RFC 5730 to 5733, 3915 and 5910 define the schemas, taken from the IANA registry (the file hashes are pinned in the repository).
- The fee and domainrobot schemas are copied byte for byte from the InterNetX sources.
- Confidence: the schemas are authoritative. The exact wording of `reason` comes from the validator library and may change between versions; match on the result code and the element name, not on the full reason text.
