//go:build unit

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

const (
	recEPP   = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`
	recLogin = recEPP + `<command><login><clID>FAKE-ID</clID><pw>FAKE-PW-1234</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login><clTRID>l1</clTRID></command></epp>`
	recOK    = recEPP + `<response><result code="1000"><msg>ok</msg></result><trID><clTRID>%s</clTRID><svTRID>s</svTRID></trID></response></epp>`
	recInfo  = recEPP + `<command><info><contact:info xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>FAKE-CID</contact:id></contact:info></info><clTRID>c1</clTRID></command></epp>`
)

func recResp(id string) string { return strings.Replace(recOK, "%s", id, 1) }

func recFrames(t *testing.T, docs ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, d := range docs {
		require.NoError(t, frame.WriteFrame(&b, []byte(d)))
	}
	return b.Bytes()
}

func writeIn(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.bin")
	require.NoError(t, os.WriteFile(p, data, 0o600))
	return p
}

func rec(args []string, stdin string) (int, string, string) {
	var o, e bytes.Buffer
	code := runRecording(args, strings.NewReader(stdin), &o, &e)
	return code, o.String(), e.String()
}

func TestRecordingUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"bogus"}, {"import"}, {"import", "-o", "x"}, {"import", "-o", "x", "a", "b"},
		{"import", "-o", "x", "--redact=bogus", "a"}, {"import", "-o", "x", "--format=bogus", "a"},
		{"import", "-o", "x", "--strip-prefix", "(", "a"}, {"lint"}, {"lint", "a", "b"}} {
		code, _, errOut := rec(args, "")
		assert.Equal(t, 2, code, args)
		assert.Contains(t, errOut, "usage:", args)
	}
}

func TestRecordingImportAndLint(t *testing.T) {
	in := writeIn(t, recFrames(t, recLogin, recResp("l1"), recInfo, recResp("c1")))
	out := filepath.Join(t.TempDir(), "out.yaml")
	code, _, errOut := rec([]string{"import", "-o", out, in}, "")
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, errOut, "imported 1 exchanges, dropped 1 login, skipped 0 (unpaired/garbled), 0 redaction failures")
	if runtime.GOOS != "windows" {
		st, err := os.Stat(out)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), st.Mode().Perm())
	}
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "FAKE-PW")
	assert.NotContains(t, string(data), "FAKE-CID")

	code, so, _ := rec([]string{"lint", out}, "")
	assert.Equal(t, 0, code)
	assert.Equal(t, out+": ok (1 exchanges, redaction=strict)\n", so)

	code, _, errOut = rec([]string{"import", "-o", out, in}, "")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "already exists")
	code, _, errOut = rec([]string{"import", "--force", "-o", out, in}, "")
	assert.Equal(t, 0, code, errOut)
}

func TestRecordingImportStdinAndDiagnostics(t *testing.T) {
	out := filepath.Join(t.TempDir(), "o.yaml")
	log := "2026 INFO >> " + recInfo + "\n2026 INFO << " + recResp("c1") + "\n2026 INFO << " + recResp("zz") + "\n"
	code, _, errOut := rec([]string{"import", "--format", "xml", "--strip-prefix", `^\S+ \w+ (>>|<<) `, "-o", out, "-"}, log)
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, errOut, "diagnostic: line 3: response with no command")
}

func TestRecordingImportNoneWarns(t *testing.T) {
	in := writeIn(t, recFrames(t, recInfo, recResp("c1")))
	out := filepath.Join(t.TempDir(), "o.yaml")
	code, _, errOut := rec([]string{"import", "--redact=none", "-o", out, in}, "")
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, errOut, "WARNING: --redact=none")
	assert.Contains(t, errOut, "UNREDACTED")
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Contains(t, string(data), "redacted: false")
	code, _, errOut = rec([]string{"lint", out}, "")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "header-unredacted")
	assert.Contains(t, errOut, "1 finding\n")
}

func TestRecordingImportZeroExchanges(t *testing.T) {
	in := writeIn(t, recFrames(t, recLogin, recResp("l1")))
	out := filepath.Join(t.TempDir(), "o.yaml")
	code, _, errOut := rec([]string{"import", "-o", out, in}, "")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "no exchanges imported")
	_, err := os.Stat(out)
	assert.True(t, os.IsNotExist(err))
}

func TestRecordingLintErrors(t *testing.T) {
	code, _, errOut := rec([]string{"lint", filepath.Join(t.TempDir(), "missing.yaml")}, "")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "error:")
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	require.NoError(t, os.WriteFile(bad, []byte("not: [valid"), 0o600))
	code, _, _ = rec([]string{"lint", bad}, "")
	assert.Equal(t, 1, code)
}
