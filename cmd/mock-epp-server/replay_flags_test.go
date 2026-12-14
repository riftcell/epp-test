//go:build unit

package main

import (
	"flag"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

const replayTestResp = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>ok</msg></result><trID><clTRID>A</clTRID><svTRID>B</svTRID></trID></response></epp>`

func writeRec(t *testing.T, redacted bool, resp string) string {
	t.Helper()
	lvl := record.Level("strict")
	if !redacted {
		lvl = record.Level("none")
	}
	rec := record.Recording{
		Header:    record.Header{Version: 1, Started: "2025-03-01T00:00:00Z", Source: record.SourceImport, Tool: "test", Redacted: redacted, Redaction: lvl},
		Exchanges: []record.Exchange{{Seq: 1, Command: "domain:info", ID: "a.example", Request: "<epp/>", Response: resp}},
	}
	data, err := yaml.Marshal(&rec)
	require.NoError(t, err)
	p := filepath.Join(t.TempDir(), "rec.yaml")
	require.NoError(t, record.WriteFileAtomic(p, data, false))
	return p
}

func TestLoadReplay(t *testing.T) {
	rec, warns, err := loadReplay("")
	require.NoError(t, err)
	assert.Nil(t, rec)
	assert.Empty(t, warns)

	p := writeRec(t, true, replayTestResp)
	rec, warns, err = loadReplay(p)
	require.NoError(t, err)
	require.NotNil(t, rec)
	assert.Empty(t, warns)

	p = writeRec(t, false, replayTestResp)
	rec, warns, err = loadReplay(p)
	require.NoError(t, err)
	require.NotNil(t, rec)
	require.Len(t, warns, 1)
	assert.True(t, strings.HasPrefix(warns[0], "WARNING: replay recording "+p+" is NOT redacted (redacted: false); it may contain credentials and personal data. Never commit it."))

	p = writeRec(t, true, strings.Replace(replayTestResp, "<msg>ok</msg>", "<msg>ok</msg><x>-----BEGIN PRIVATE KEY-----</x>", 1))
	_, warns, err = loadReplay(p)
	require.NoError(t, err)
	require.NotEmpty(t, warns)
	assert.True(t, strings.HasPrefix(warns[0], "warning: recording lint: "))

	bad := filepath.Join(t.TempDir(), "bad.yaml")
	require.NoError(t, record.WriteFileAtomic(bad, []byte("not: [valid"), false))
	_, _, err = loadReplay(bad)
	assert.Error(t, err)
}

func TestReplayFlagPrecedence(t *testing.T) {
	build := func(args ...string) (string, bool, error) {
		strict, err := envBool(envReplayStrict, false)
		if err != nil {
			return "", false, err
		}
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		p := fs.String("replay", envString(envReplay, ""), "")
		st := fs.Bool("replay-strict", strict, "")
		require.NoError(t, fs.Parse(args))
		return *p, *st, nil
	}
	p, st, err := build()
	require.NoError(t, err)
	assert.Equal(t, "", p)
	assert.False(t, st)

	t.Setenv(envReplay, "/env.yaml")
	t.Setenv(envReplayStrict, "true")
	p, st, err = build()
	require.NoError(t, err)
	assert.Equal(t, "/env.yaml", p)
	assert.True(t, st)

	p, st, err = build("-replay", "/flag.yaml", "-replay-strict=false")
	require.NoError(t, err)
	assert.Equal(t, "/flag.yaml", p)
	assert.False(t, st)

	t.Setenv(envReplayStrict, "maybe")
	_, _, err = build()
	assert.Error(t, err)
}
