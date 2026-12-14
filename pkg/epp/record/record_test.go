//go:build unit

package record

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func recordOne(t *testing.T, level Level, req, resp string) (*Writer, *Recording) {
	t.Helper()
	var buf bytes.Buffer
	w := newTestWriter(t, &buf, level)
	require.NoError(t, w.Record([]byte(req), []byte(resp)))
	require.NoError(t, w.Finish())
	rec, err := Parse("t", buf.Bytes())
	require.NoError(t, err)
	return w, rec
}

func TestRecordLoginDropped(t *testing.T) {
	w, rec := recordOne(t, LevelNone, canaryLoginReq, okResp)
	assert.Empty(t, rec.Exchanges)
	assert.Equal(t, 1, w.Stats().DroppedLogin)
}

func TestRecordSkipped(t *testing.T) {
	cases := map[string]string{
		"hello":   `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>`,
		"logout":  `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><logout/><clTRID>x</clTRID></command></epp>`,
		"doctype": `<!DOCTYPE a><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="req"/></command></epp>`,
		"malf":    `<epp><`,
		"unknown": `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><foo/></command></epp>`,
	}
	for name, req := range cases {
		w, rec := recordOne(t, LevelStrict, req, okResp)
		assert.Empty(t, rec.Exchanges, name)
		assert.Equal(t, 1, w.Stats().Skipped, name)
	}
	w, rec := recordOne(t, LevelStrict, canaryPollReq, `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><greeting/></epp>`)
	assert.Empty(t, rec.Exchanges)
	assert.Equal(t, 1, w.Stats().Skipped)
}

func TestRecordIDs(t *testing.T) {
	_, rec := recordOne(t, LevelStrict, canaryTransfer, okResp)
	require.Len(t, rec.Exchanges, 1)
	assert.Equal(t, "domain:transfer", rec.Exchanges[0].Command)
	assert.Equal(t, "canary-domain.test", rec.Exchanges[0].ID)
	assert.False(t, rec.Exchanges[0].IDRedacted)

	_, rec = recordOne(t, LevelNames, canaryTransfer, okResp)
	assert.Equal(t, "d1.example.test", rec.Exchanges[0].ID)
	assert.True(t, rec.Exchanges[0].IDRedacted)

	_, rec = recordOne(t, LevelStrict, canaryContactInfoReq, canaryContactInfoResp)
	ex := rec.Exchanges[0]
	assert.Equal(t, "c-1", ex.ID)
	assert.True(t, ex.IDRedacted)
	assert.Contains(t, ex.Request, "c-1")
	assert.Contains(t, ex.Response, "c-1")

	chk := `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.test</domain:name><domain:name>b.test</domain:name></domain:check></check></command></epp>`
	_, rec = recordOne(t, LevelStrict, chk, okResp)
	assert.Equal(t, "a.test", rec.Exchanges[0].ID)
}

func TestRecordRedactFailure(t *testing.T) {
	var buf bytes.Buffer
	var msgs []string
	w, err := NewWriter(&buf, Options{Level: LevelStrict, Source: SourceMockTap, Warn: func(s string) { msgs = append(msgs, s) }})
	require.NoError(t, err)
	// Valid enough for Parse and the response root check, but the response is cut off later.
	require.NoError(t, w.Record([]byte(canaryPollReq), []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><x CANARY-LEAK`)))
	assert.Equal(t, 0, w.Stats().Recorded)
	assert.Equal(t, 1, w.Stats().RedactFailed) // truncated document: fail closed

	bad := `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>CANARY-LEAK</msg></result></response><!-- <?pi?> --><?pi x?></epp>`
	require.NoError(t, w.Record([]byte(canaryPollReq), []byte(bad)))
	assert.Equal(t, 0, w.Stats().Recorded)
	assert.Equal(t, 2, w.Stats().RedactFailed)
	require.Len(t, msgs, 2)
	assert.Contains(t, msgs[1], "poll")
	assert.NotContains(t, msgs[1], "CANARY-LEAK")
}

func TestObserveGreeting(t *testing.T) {
	var buf bytes.Buffer
	w := newTestWriter(t, &buf, LevelStrict)
	w.ObserveGreeting([]byte(canaryPollReq))
	assert.Empty(t, w.Header().ExtURIs)
	w.ObserveGreeting([]byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><greeting><svcMenu><version>1.0</version><svcExtension><extURI>urn:a</extURI><extURI> urn:b </extURI></svcExtension></svcMenu></greeting></epp>`))
	assert.Equal(t, []string{"urn:a", "urn:b"}, w.Header().ExtURIs)
}
