# Stdlib encoding/xml spike (XML-01)

Date: 2026-12-18
Toolchain: go version go1.26.12 linux/amd64 (GOTOOLCHAIN=go1.26.12)

## Method

On a scratch copy of the repository (`git archive HEAD`), every import of
`github.com/nbio/xml` was replaced with `encoding/xml`:

    grep -rl '"github.com/nbio/xml"' --include=*.go . | xargs sed -i 's#"github.com/nbio/xml"#"encoding/xml"#'
    go build ./...
    go test -tags unit -count=1 -run 'XMLCorpusV14|ClientFramesV14' ./pkg/epp/xml/ ./pkg/registrar/epp/

The build succeeds; the frozen v1.4.0 corpus is the byte-exact oracle.

## Results

| Corpus group                              | Result | Detail                        |
|-------------------------------------------|--------|-------------------------------|
| Struct marshal (73 structs)               | FAIL   | 41 subtests differ            |
| Struct unmarshal round-trip (12 responses)| FAIL   | prefixed XMLName not matched  |
| Client wire frames (38 operations)        | FAIL   | 40 failure lines              |
| Index / drift checks                      | PASS   | no production code involved   |

## Marshal diff

Expected (v1.4.0, nbio/xml):

    <contact:check xmlns:contact="urn:ietf:params:xml:ns:contact-1.0">

Stdlib emits:

    <contact:check xmlns="urn:ietf:params:xml:ns:contact-1.0">

The prefix is kept on the element name but the namespace declaration is
written as a default namespace instead of `xmlns:contact=`, so the prefix is
unbound. EPP registrars validate namespace declarations strictly.

## Unmarshal error

    expected element type <epp:epp> but have <epp>

(and the same for `<epp:greeting>`). Struct tags using the prefixed
`"urn:ietf:params:xml:ns:epp-1.0 epp:epp"` form do not match under stdlib.

Reference: golang/go#48821 (encoding/xml namespace prefix handling).

Decision: stdlib fails the golden corpus, so the pinned nbio/xml source is copied into internal/xmlns (D-03).
