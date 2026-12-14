//go:build unit

package record

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestWriter(t *testing.T, buf *bytes.Buffer, level Level) *Writer {
	t.Helper()
	w, err := NewWriter(buf, Options{Level: level, Source: SourceMockTap, Started: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	return w
}

func TestWriterHeader(t *testing.T) {
	var b bytes.Buffer
	h := newTestWriter(t, &b, "").Header()
	assert.True(t, h.Redacted)
	assert.Equal(t, LevelStrict, h.Redaction)
	assert.Equal(t, []string{"secrets", "contact-pii", "contact-id", "clid"}, h.Pseudonymised)
	assert.Equal(t, "2026-12-12T10:00:00Z", h.Started)
	assert.Equal(t, []string{"secrets", "contact-pii", "contact-id", "clid", "names"}, newTestWriter(t, &b, LevelNames).Header().Pseudonymised)
	hn := newTestWriter(t, &b, LevelNone).Header()
	assert.False(t, hn.Redacted)
	assert.Empty(t, hn.Pseudonymised)
	_, err := NewWriter(&b, Options{Source: "bogus"})
	assert.Error(t, err)
}

func TestWriterRoundTrip(t *testing.T) {
	var b bytes.Buffer
	w := newTestWriter(t, &b, LevelStrict)
	w.SetExtURIs([]string{"urn:x"})
	var want []Exchange
	for i := 0; i < 3; i++ {
		ex := Exchange{Seq: 99, Command: "domain:info", ID: "example.com", Request: "<a>\r\n</a>", Response: "<b/>"}
		require.NoError(t, w.Append(ex))
		ex.Seq = i + 1
		ex.Request = "<a>\n</a>"
		want = append(want, ex)
	}
	w.SetExtURIs([]string{"late"})
	require.NoError(t, w.Finish())
	require.NoError(t, w.Finish())
	rec, err := Parse("w", b.Bytes())
	require.NoError(t, err)
	assert.Equal(t, want, rec.Exchanges)
	assert.Equal(t, []string{"urn:x"}, rec.ExtURIs)
	assert.Equal(t, 3, w.Stats().Recorded)
}

func TestWriterFinishEmpty(t *testing.T) {
	var b bytes.Buffer
	w := newTestWriter(t, &b, LevelStrict)
	require.NoError(t, w.Finish())
	require.NoError(t, w.Finish())
	rec, err := Parse("w", b.Bytes())
	require.NoError(t, err)
	assert.Empty(t, rec.Exchanges)
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriterWriteFailure(t *testing.T) {
	var warns []string
	w, err := NewWriter(failWriter{}, Options{Source: SourceProxy, Warn: func(s string) { warns = append(warns, s) }})
	require.NoError(t, err)
	ex := Exchange{Command: "poll", Request: "a", Response: "b"}
	assert.Error(t, w.Append(ex))
	assert.NoError(t, w.Append(ex))
	assert.NoError(t, w.Append(ex))
	assert.Len(t, warns, 1)
}

func TestWriterCount(t *testing.T) {
	var b bytes.Buffer
	w := newTestWriter(t, &b, LevelStrict)
	w.count("login")
	w.count("skipped")
	w.count("redact")
	assert.Equal(t, Stats{DroppedLogin: 1, Skipped: 1, RedactFailed: 1}, w.Stats())
}
