# XSD validator spike

Date: 2026-12-23

Question: can a pure-Go XSD 1.0 validator check EPP frames (IANA base and object schemas plus the fee and domainrobot extensions) well enough to ship inside the mock server and the Go client, with no cgo, no libxml2 and no network?

Library tried first: `github.com/cB-Sigma/xsd` v1.0.0 (Apache-2.0, standard library only, go 1.26.0). The fallback, `github.com/knroy/go-xml/v2`, was not needed and is not in `go.mod`.

Decision: GO (github.com/cB-Sigma/xsd v1.0.0)

## Criteria

- All 9 embedded schemas load without error (7 IANA schemas, fee-1.0, domainrobot ext-1.0).
- Every good corpus frame is accepted.
- Every bad corpus frame is rejected, including an empty host name, out-of-order children, a length facet that is only violated after unescaping `&amp;`/`&lt;`, a secDNS key tag outside unsignedShort, a response without trID, and empty nameserver or address removals.
- Validation is safe from 32 concurrent goroutines under `-race`.
- Loading and validating never touch the network (the test replaces the HTTP transport and DNS dialer with functions that fail the test).
- Namespaces without a loaded schema are skipped, not failed, and known namespaces stay strict.

## Outcome per corpus case

| Case | Direction | Expected | Actual |
| --- | --- | --- | --- |
| domain:create with secDNS:create | request | accept | accept |
| host:create | request | accept | accept |
| contact:create | request | accept | accept |
| domain check with fee:check | request | accept | accept |
| domain:update removing a nameserver | request | accept | accept |
| hello | request | accept | accept |
| domainrobot authinfo1 resData | response | accept | accept |
| domain infData with rgp:infData | response | accept | accept |
| domain chkData with fee:chkData | response | accept | accept |
| domain:create children out of order | request | reject | reject (period out of order, expected name) |
| host:create with empty host:name | request | reject | reject (length 0, minimum 1) |
| registrant `a&amp;b&lt;...` | request | reject | reject (length measured after unescaping) |
| secDNS keyTag 99999999 | request | reject | reject (above 65535 of unsignedShort) |
| response without trID | response | reject | reject (needs at least 1 trID) |
| domain:update with empty `domain:rem/domain:ns` | request | reject | reject (needs hostAttr or hostObj) |
| host:update with empty `host:rem/host:addr` | request | reject | reject (length 0, minimum 3) |
| response frame sent as a request | request | reject | reject (direction check) |
| raw `&`, raw `<`, DOCTYPE, mismatched tag | request | reject | reject (not well-formed XML) |
| unknown extension namespace (alone, mixed with secDNS, in resData) | both | accept, namespace skipped | accept, namespace skipped, one warning per process |
| fee:command with `name="bogus"` | request | reject | reject (known namespace stays strict) |
| login with a 43 character pw | request | reject, pw not in Reason | reject, value shown as `<redacted>` in Reason, full text only in Raw |

## Findings

1. The IANA imports carry no `schemaLocation`, so the loader finds nothing on its own. Every root document must be passed to `xsd.LoadFiles` explicitly. The two imports of the internetx base documents inside the fee and domainrobot schemas are reported as ignored load warnings, which is expected.
2. An element in a namespace with no loaded schema fails the strict `##other` wildcard of `command/extension`, `response/extension`, `response/resData` and the command payload. The validator therefore builds its own element tree, removes unknown-namespace subtrees (removing an `extension` or `resData` left empty), records the namespace in `Result.Skipped` and warns once per namespace. The library's `Options.Child` hook alone is not enough because it leaves the emptied parent behind.
3. The internetx copies of the RFC 5730 to 5733 base schemas must not be embedded next to the IANA ones: they redeclare the eppcom types and loading fails with a duplicate-declaration error. Only the fee and domainrobot extension schemas are taken from that source, byte for byte.

A fourth, smaller point: the repository converts CRLF to LF on commit, and the IANA `rgp-1.0.xsd` uses CRLF. The schemas directory therefore carries a `.gitattributes` with `-text`, so the committed bytes match the recorded sha256.

## Size

A throwaway binary that only builds the bundle and validates one frame is 3457184 bytes (CGO_ENABLED=0, `-ldflags="-s -w"`, go1.27.5, linux/amd64). A hello-world with `fmt` is 1519776 bytes. The difference of 1937408 bytes is an upper bound on the cost of adding the package to a binary: the mock server already links `encoding/xml`, `regexp` and `log`, so the real delta is smaller. For reference, `mock-epp-server` built before the package is wired in measures 19976352 bytes with this toolchain (the cap file records 19042466 with go1.26.12). Once wired in, `mock-epp-server` measures 20308130 bytes, a delta of 331778 bytes over the 19976352 before; `mock-rri-server` does not link the package. The cap in `scripts/size-budget.txt` was raised to 22340000.

## Re-running

```
go test -tags unit -race -count=1 ./internal/eppxsd/
```

The corpus lives in `internal/eppxsd/testdata/corpus.go`. `TestProvenanceMatchesFiles` and `TestInternetxCopiesMatchThirdParty` fail when an embedded schema drifts from `internal/eppxsd/schemas/PROVENANCE` or from `third_party/internetx`.
