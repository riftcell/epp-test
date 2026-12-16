//go:build unit

package record

import (
	"bytes"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket/layers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fxStep struct {
	fromClient bool
	payload    []byte
}

var fxT0 = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

// fxConv builds the packets of one TCP conversation, one packet per step, starting at start and
// 10ms apart, with a SYN handshake omitted (captures may start mid-session).
func fxConv(client, server string, start time.Time, steps ...fxStep) []fxPkt {
	var out []fxPkt
	cseq, sseq := uint32(1000), uint32(5000)
	for i, s := range steps {
		p := fxPkt{Payload: s.payload, TS: start.Add(time.Duration(i) * 10 * time.Millisecond)}
		if s.fromClient {
			p.Src, p.Dst, p.Seq = client, server, cseq
			cseq += uint32(len(s.payload))
		} else {
			p.Src, p.Dst, p.Seq = server, client, sseq
			sseq += uint32(len(s.payload))
		}
		out = append(out, p)
	}
	return out
}

func plainSession(client, server string, start time.Time) []fxPkt {
	return fxConv(client, server, start,
		fxStep{false, eppFrames(fxGreeting)},
		fxStep{true, eppFrames(fxLogin)},
		fxStep{false, eppFrames(fxLoginOK)},
		fxStep{true, eppFrames(fxCheck("example.com"))},
		fxStep{false, eppFrames(fxCheckOK("example.com"))},
	)
}

func sortPkts(p []fxPkt) []fxPkt {
	sort.SliceStable(p, func(i, j int) bool { return p[i].TS.Before(p[j].TS) })
	return p
}

func importCapture(t *testing.T, data []byte, opts ImportOptions) (Stats, string, []Diagnostic, error) {
	t.Helper()
	var buf bytes.Buffer
	w := newImportWriter(t, &buf, LevelStrict)
	diags, err := Import(bytes.NewReader(data), opts, w)
	require.NoError(t, w.Finish())
	return w.Stats(), buf.String(), diags, err
}

func TestImportPcapSingleFlow(t *testing.T) {
	data := buildPcap(t, layers.LinkTypeEthernet, false, false, plainSession("10.0.0.1:50000", "10.0.0.2:700", fxT0))
	for _, format := range []string{"pcap", "auto"} {
		st, out, diags, err := importCapture(t, data, ImportOptions{Format: format})
		require.NoError(t, err, format)
		assert.Empty(t, diags, format)
		assert.Equal(t, 1, st.Recorded, format)
		assert.Equal(t, 1, st.DroppedLogin, format)
		assert.Contains(t, out, "urn:ietf:params:xml:ns:secDNS-1.1", format)
		assert.NotContains(t, out, "fake-secret-pw", format)
	}
	// plain frames still sniff as frames
	st, _, _, err := importCapture(t, framesOf(t, sessionDocs()), ImportOptions{})
	require.NoError(t, err)
	assert.Positive(t, st.Recorded)
}

func TestImportPcapng(t *testing.T) {
	data := buildPcapng(t, []layers.LinkType{layers.LinkTypeEthernet}, plainSession("10.0.0.1:50000", "10.0.0.2:700", fxT0))
	st, _, diags, err := importCapture(t, data, ImportOptions{})
	require.NoError(t, err)
	assert.Empty(t, diags)
	assert.Equal(t, 1, st.Recorded)
}

func TestImportPcapInterleavedFlows(t *testing.T) {
	// A's command is pending while B's full exchange happens; B's response must not pair with it.
	a := fxConv("10.0.0.1:50000", "10.0.0.2:700", fxT0, fxStep{true, eppFrames(fxCheck("a.com"))})
	a = append(a, fxPkt{Src: "10.0.0.2:700", Dst: "10.0.0.1:50000", Seq: 5000, Payload: eppFrames(fxCheckOK("a.com")), TS: fxT0.Add(200 * time.Millisecond)})
	b := fxConv("10.0.0.3:50001", "10.0.0.2:700", fxT0.Add(5*time.Millisecond),
		fxStep{true, eppFrames(fxCheck("b.com"))},
		fxStep{false, eppFrames(fxCheckOK("b.com"))},
	)
	data := buildPcap(t, layers.LinkTypeEthernet, false, false, sortPkts(append(a, b...)))
	st, out, diags, err := importCapture(t, data, ImportOptions{})
	require.NoError(t, err)
	assert.Empty(t, diags)
	assert.Equal(t, 2, st.Recorded)
	ia, ib := strings.Index(out, "a.com"), strings.Index(out, "b.com")
	require.Positive(t, ia)
	require.Positive(t, ib)
	assert.Less(t, ia, ib, "exchanges are written in request-timestamp order")
}

func tlsFlow(client, server string, start time.Time) []fxPkt {
	return fxConv(client, server, start,
		fxStep{true, []byte{0x16, 0x03, 0x01, 0x00, 0x05, 0x01, 0, 0, 1, 0}},
		fxStep{false, []byte{0x16, 0x03, 0x03, 0x00, 0x05, 0x02, 0, 0, 1, 0}},
	)
}

func TestImportPcapTLSOnly(t *testing.T) {
	data := buildPcap(t, layers.LinkTypeEthernet, false, false, tlsFlow("10.0.0.1:50000", "10.0.0.2:700", fxT0))
	st, _, _, err := importCapture(t, data, ImportOptions{})
	require.ErrorIs(t, err, ErrTLSCapture)
	assert.Zero(t, st.Recorded)
	msg := err.Error()
	assert.Contains(t, msg, "TLS")
	assert.Contains(t, msg, "--record")
	assert.Contains(t, msg, "proxy")
	assert.NotContains(t, msg, "Wireshark")
	assert.NotContains(t, msg, "key")
}

func TestImportPcapTLSPlusPlain(t *testing.T) {
	pk := sortPkts(append(tlsFlow("10.0.0.1:50000", "10.0.0.2:700", fxT0), plainSession("10.0.0.3:50001", "10.0.0.2:700", fxT0)...))
	var rep PcapReport
	st, _, _, err := importCapture(t, buildPcap(t, layers.LinkTypeEthernet, false, false, pk), ImportOptions{Report: &rep})
	require.NoError(t, err)
	assert.Equal(t, 1, st.Recorded)
	var statuses []string
	for _, f := range rep.Flows {
		statuses = append(statuses, f.Status)
	}
	assert.ElementsMatch(t, []string{"TLS (skipped)", "imported"}, statuses)
}

func TestImportPcapPorts(t *testing.T) {
	pk := sortPkts(append(plainSession("10.0.0.1:50000", "10.0.0.2:700", fxT0), plainSession("10.0.0.3:50001", "10.0.0.2:3000", fxT0)...))
	var rep PcapReport
	st, _, _, err := importCapture(t, buildPcap(t, layers.LinkTypeEthernet, false, false, pk), ImportOptions{Ports: []uint16{700}, Report: &rep})
	require.NoError(t, err)
	assert.Equal(t, 1, st.Recorded)
	assert.Len(t, rep.Flows, 1)
}

func TestImportPcapLimits(t *testing.T) {
	t.Run("flows", func(t *testing.T) {
		var pk []fxPkt
		for i := 0; i < 5; i++ {
			pk = append(pk, plainSession("10.0.0.1:"+itoa(50000+i), "10.0.0.2:700", fxT0.Add(time.Duration(i)*time.Second))...)
		}
		var rep PcapReport
		_, _, diags, err := importCapture(t, buildPcap(t, layers.LinkTypeEthernet, false, false, pk), ImportOptions{Report: &rep, limits: &pcapLimits{MaxFlows: 2}})
		require.NoError(t, err)
		assert.Len(t, rep.Flows, 2)
		assert.Contains(t, diagMsgs(diags), "flow limit exceeded (3 flows ignored)")
	})
	t.Run("packets", func(t *testing.T) {
		data := buildPcap(t, layers.LinkTypeEthernet, false, false, plainSession("10.0.0.1:50000", "10.0.0.2:700", fxT0))
		_, _, diags, err := importCapture(t, data, ImportOptions{limits: &pcapLimits{MaxPackets: 3}})
		require.NoError(t, err)
		found := false
		for _, m := range diagMsgs(diags) {
			if len(m) >= 20 && m[:20] == "packet limit reached" {
				found = true
			}
		}
		assert.True(t, found, "%v", diags)
	})
	t.Run("input", func(t *testing.T) {
		pk := plainSession("10.0.0.1:50000", "10.0.0.2:700", fxT0)
		data := buildPcap(t, layers.LinkTypeEthernet, false, false, pk)
		// keep the greeting, login pair and check command; cut off inside the last packet
		st, _, diags, err := importCapture(t, data, ImportOptions{MaxInput: int64(len(data)) - 100})
		require.NoError(t, err)
		assert.Zero(t, st.Recorded)
		assert.NotEmpty(t, diags)
		assert.Contains(t, diagMsgs(diags), "input truncated at "+itoa(len(data)-100)+" bytes")
	})
}

func TestImportPcapTruncatedFile(t *testing.T) {
	pk := plainSession("10.0.0.1:50000", "10.0.0.2:700", fxT0)
	pk = append(pk, fxConv("10.0.0.1:50000", "10.0.0.2:700", fxT0.Add(time.Second), fxStep{true, eppFrames(fxCheck("x.com"))})...)
	pk[len(pk)-1].Seq = 1000 + uint32(len(eppFrames(fxLogin))+len(eppFrames(fxCheck("example.com"))))
	data := buildPcap(t, layers.LinkTypeEthernet, false, false, pk)
	st, _, diags, err := importCapture(t, data[:len(data)-20], ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, st.Recorded)
	found := false
	for _, m := range diagMsgs(diags) {
		if len(m) > 20 && m[:20] == "capture read error: " {
			found = true
		}
	}
	assert.True(t, found, "%v", diags)
}

func diagMsgs(d []Diagnostic) []string {
	var out []string
	for _, x := range d {
		out = append(out, x.Msg)
	}
	return out
}

func itoa(n int) string { return string(appendInt(nil, n)) }

func appendInt(b []byte, n int) []byte {
	if n >= 10 {
		b = appendInt(b, n/10)
	}
	return append(b, byte('0'+n%10))
}
