//go:build unit

package fault_test

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

// capture runs ApplyResponseFault and returns the bytes written, the returned body and action.
func capture(t *testing.T, e *fault.FaultEngine, body []byte) (written, out []byte, act fault.FaultAction) {
	t.Helper()
	c, s := net.Pipe()
	done := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(s)
		done <- b
	}()
	out, act = e.ApplyResponseFault(c, body)
	_ = c.Close()
	select {
	case written = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout reading written bytes")
	}
	_ = s.Close()
	return written, out, act
}

func newEngine(t *testing.T, p fault.FaultProfile, opts ...fault.EngineOption) *fault.FaultEngine {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	return fault.NewFaultEngine(p, opts...)
}

func TestV14BytesUnchanged(t *testing.T) {
	body := []byte("0123456789")

	w, out, act := capture(t, newEngine(t, fault.FaultProfile{MalformedFrame: "length_overflow"}), body)
	assert.Equal(t, append([]byte{0, 0, 0, 114}, body...), w)
	assert.Nil(t, out)
	assert.Equal(t, fault.ActionDisconnect, act)

	w, out, act = capture(t, newEngine(t, fault.FaultProfile{MalformedFrame: "invalid_xml"}), body)
	assert.Empty(t, w)
	assert.Equal(t, `<?xml version="1.0"?><not valid xml<<<`, string(out))
	assert.Equal(t, fault.ActionAllow, act)

	_, out, act = capture(t, newEngine(t, fault.FaultProfile{MalformedFrame: "garbage"}), body)
	assert.Equal(t, []byte{0xFF, 0xFE, 0x00, 0x01, 0xDE, 0xAD, 0xBE, 0xEF}, out)
	assert.Equal(t, fault.ActionAllow, act)
}

func TestMalformedKindsBytes(t *testing.T) {
	body := []byte("0123456789") // n=10
	tests := []struct {
		kind    string
		framing fault.Framing
		want    []byte
	}{
		{"length_overflow", fault.FramingRRI, append([]byte{0, 0, 0, 110}, body...)},
		{"length_huge", fault.FramingEPP, []byte{0xFF, 0xFF, 0xFF, 0xFF}},
		{"length_huge", fault.FramingRRI, []byte{0xFF, 0xFF, 0xFF, 0xFF}},
		{"zero_length", fault.FramingEPP, []byte{0, 0, 0, 0}},
		{"zero_length", fault.FramingRRI, []byte{0, 0, 0, 0}},
		{"short_header", fault.FramingEPP, []byte{0, 0}},
		{"short_header", fault.FramingRRI, []byte{0, 0}},
		{"truncate_close", fault.FramingEPP, append([]byte{0, 0, 0, 14}, body[:5]...)},
		{"truncate_close", fault.FramingRRI, append([]byte{0, 0, 0, 10}, body[:5]...)},
	}
	for _, tc := range tests {
		t.Run(tc.kind, func(t *testing.T) {
			e := newEngine(t, fault.FaultProfile{MalformedFrame: tc.kind}, fault.WithFraming(tc.framing))
			w, out, act := capture(t, e, body)
			assert.Equal(t, tc.want, w)
			assert.Nil(t, out)
			assert.Equal(t, fault.ActionDisconnect, act)
		})
	}
}

func TestPerOpKindFiresEveryTimeGlobalOnce(t *testing.T) {
	body := []byte("abcd")
	p := fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:check", MalformedFrame: "zero_length"}}}
	e := newEngine(t, p)
	for i := 0; i < 2; i++ {
		act, _ := e.OnCommand("domain:check", "")
		assert.Equal(t, fault.ActionAllow, act)
		w, _, a := capture(t, e, body)
		assert.Equal(t, []byte{0, 0, 0, 0}, w)
		assert.Equal(t, fault.ActionDisconnect, a)
	}
	// non-matching command passes through
	e.OnCommand("domain:info", "")
	w, out, a := capture(t, e, body)
	assert.Empty(t, w)
	assert.Equal(t, body, out)
	assert.Equal(t, fault.ActionAllow, a)

	g := newEngine(t, fault.FaultProfile{MalformedFrame: "zero_length"})
	w, _, _ = capture(t, g, body)
	assert.Equal(t, []byte{0, 0, 0, 0}, w)
	w, out, a = capture(t, g, body)
	assert.Empty(t, w)
	assert.Equal(t, body, out)
	assert.Equal(t, fault.ActionAllow, a)
}

func TestGlobalKindScopedToLogins(t *testing.T) {
	body := []byte("abcd")
	e := newEngine(t, fault.FaultProfile{MalformedFrame: "zero_length", Logins: []string{"a"}})
	e.SetLogin("b")
	w, out, _ := capture(t, e, body)
	assert.Empty(t, w)
	assert.Equal(t, body, out)
	e.SetLogin("a")
	w, _, a := capture(t, e, body)
	assert.Equal(t, []byte{0, 0, 0, 0}, w)
	assert.Equal(t, fault.ActionDisconnect, a)
}
