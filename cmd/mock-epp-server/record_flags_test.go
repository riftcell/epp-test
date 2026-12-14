//go:build unit

package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

var recStart = time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)

func TestOpenRecorderOff(t *testing.T) {
	w, fin, err := openRecorder("", "strict", recStart, &bytes.Buffer{})
	require.NoError(t, err)
	assert.Nil(t, w)
	assert.Nil(t, fin)
}

func TestOpenRecorderCreatesPrivateFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.yaml")
	var stderr bytes.Buffer
	w, fin, err := openRecorder(p, "strict", recStart, &stderr)
	require.NoError(t, err)
	require.NotNil(t, w)
	if runtime.GOOS != "windows" {
		st, err := os.Stat(p)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), st.Mode().Perm())
	}
	line, err := fin()
	require.NoError(t, err)
	assert.Equal(t, "record="+p+" (0 exchanges, 0 login dropped, 0 skipped, 0 redaction failures)", line)
	assert.Empty(t, stderr.String())
	rec, err := record.LoadFile(p)
	require.NoError(t, err)
	assert.Equal(t, record.SourceMockTap, rec.Source)
	assert.Equal(t, "2026-01-15T10:00:00Z", rec.Started)
	assert.True(t, rec.Redacted)
}

func TestOpenRecorderExisting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o600))
	_, _, err := openRecorder(p, "strict", recStart, &bytes.Buffer{})
	require.ErrorContains(t, err, "already exists")
}

func TestOpenRecorderNone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.yaml")
	var stderr bytes.Buffer
	_, fin, err := openRecorder(p, "none", recStart, &stderr)
	require.NoError(t, err)
	assert.Contains(t, stderr.String(), "WARNING: --redact=none")
	_, err = fin()
	require.NoError(t, err)
	rec, err := record.LoadFile(p)
	require.NoError(t, err)
	assert.False(t, rec.Redacted)
}

func TestOpenRecorderBadLevel(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.yaml")
	_, _, err := openRecorder(p, "bogus", recStart, &bytes.Buffer{})
	require.Error(t, err)
	_, statErr := os.Stat(p)
	assert.True(t, os.IsNotExist(statErr), "no file created for a bad level")
}

func TestDiscardRecorderNoop(t *testing.T) {
	assert.NotPanics(t, func() { discardRecorder("", nil) })
}

func TestDiscardRecorderRemovesFile(t *testing.T) {
	for name, open := range map[string]func(string, string, time.Time, *bytes.Buffer) (func() (string, error), error){
		"tap": func(p, l string, s time.Time, b *bytes.Buffer) (func() (string, error), error) {
			_, fin, err := openRecorder(p, l, s, b)
			return fin, err
		},
		"proxy": func(p, l string, s time.Time, b *bytes.Buffer) (func() (string, error), error) {
			_, fin, err := openProxyRecorder(p, l, s, b)
			return fin, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "rec.json")
			fin, err := open(p, "strict", recStart, &bytes.Buffer{})
			require.NoError(t, err)
			discardRecorder(p, fin)
			_, err = os.Stat(p)
			assert.True(t, os.IsNotExist(err))
			_, fin, err = openRecorder(p, "strict", recStart, &bytes.Buffer{})
			require.NoError(t, err)
			_, _ = fin() //nolint:errcheck // test cleanup
		})
	}
}

func TestDiscardRecorderAfterListenFailure(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = busy.Close() }) //nolint:errcheck // test cleanup
	p := filepath.Join(t.TempDir(), "rec.json")
	_, fin, err := openRecorder(p, "strict", recStart, &bytes.Buffer{})
	require.NoError(t, err)
	_, lerr := net.Listen("tcp", busy.Addr().String())
	require.Error(t, lerr)
	discardRecorder(p, fin)
	_, err = os.Stat(p)
	assert.True(t, os.IsNotExist(err))
}
