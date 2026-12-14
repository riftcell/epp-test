//go:build unit

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/fixture"
)

func writeFixtureFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

func lintFixtures(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = runFixtures(args, &o, &e)
	return code, o.String(), e.String()
}

func TestFixtureLintExample(t *testing.T) {
	p := "testdata/fixtures-example.yaml"
	code, out, errOut := lintFixtures("lint", p)
	assert.Equal(t, 0, code)
	assert.Empty(t, errOut)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 5)
	assert.Equal(t, p+": ok (4 fixtures)", lines[0])
	for _, l := range lines[1:] {
		assert.True(t, strings.HasPrefix(l, `  fixture "`), l)
	}
}

func TestFixtureLintSemanticErrors(t *testing.T) {
	p := writeFixtureFile(t, `version: 1
fixtures:
  - name: a
    match: {command: domain:create}
    respond: {code: 99999}
  - name: b
    match: {command: domain:create, occurrence: 0}
    respond: {code: 1000}
    effect: bogus
`)
	code, _, errOut := lintFixtures("lint", p)
	assert.Equal(t, 1, code)
	assert.GreaterOrEqual(t, strings.Count(errOut, "error: "), 2, errOut)
	assert.Regexp(t, `\d+ errors\n$`, errOut)
}

func TestFixtureLintUnknownKey(t *testing.T) {
	p := writeFixtureFile(t, "version: 1\nfixtures:\n  - name: a\n    bogus: 1\n    respond: {code: 1000}\n")
	code, _, errOut := lintFixtures("lint", p)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "error: ")
	assert.Contains(t, errOut, "field")
}

func TestFixtureLintWarningOnly(t *testing.T) {
	p := writeFixtureFile(t, `version: 1
fixtures:
  - name: raw
    match: {command: poll}
    respond:
      xml: |
        <?xml version="1.0" encoding="UTF-8"?>
        <epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>x</msg></result><trID><clTRID>abc</clTRID><svTRID>def</svTRID></trID></response></epp>
`)
	code, out, errOut := lintFixtures("lint", p)
	assert.Equal(t, 0, code)
	assert.Contains(t, errOut, "warning: ")
	assert.Contains(t, errOut, "sent verbatim")
	assert.Contains(t, out, ": ok (1 fixtures)")
}

func TestFixtureLintMissingFile(t *testing.T) {
	code, _, errOut := lintFixtures("lint", filepath.Join(t.TempDir(), "nope.yaml"))
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "error: read fixtures")
}

func TestFixtureLintUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"lint"}, {"lint", "a", "b"}, {"check"}} {
		code, _, errOut := lintFixtures(args...)
		assert.Equal(t, 2, code, args)
		assert.Contains(t, errOut, "usage: mock-epp-server fixtures lint <file>", args)
	}
}

func TestFixtureListing(t *testing.T) {
	set, _, err := fixture.LoadFile("testdata/fixtures-example.yaml")
	require.NoError(t, err)
	got := fixtureListing("f.yaml", set, []string{"w1"})
	require.Len(t, got, 6)
	assert.Equal(t, "fixtures=f.yaml (4 loaded)", got[0])
	for _, l := range got[1:5] {
		assert.True(t, strings.HasPrefix(l, `  fixture "`), l)
	}
	assert.Equal(t, "warning: w1", got[5])
}
