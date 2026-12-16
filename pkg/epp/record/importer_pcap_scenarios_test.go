//go:build unit

package record

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	scClient = "10.0.0.1:50000"
	scServer = "10.0.0.2:700"
)

type scResult struct {
	out, exch string
	st        Stats
	diags     []Diagnostic
	rep       PcapReport
	err       error
}

// exchangesOf returns the exchanges section of a recording (everything after the header).
func exchangesOf(out string) string {
	_, after, _ := strings.Cut(out, "\nexchanges:")
	return after
}

func importLevel(t *testing.T, data []byte, level Level, opts ImportOptions) scResult {
	t.Helper()
	var res scResult
	var buf bytes.Buffer
	w := newImportWriter(t, &buf, level)
	opts.Report = &res.rep
	res.diags, res.err = Import(bytes.NewReader(data), opts, w)
	require.NoError(t, w.Finish())
	res.st, res.out = w.Stats(), buf.String()
	res.exch = exchangesOf(res.out)
	return res
}

func importAll(t *testing.T, data []byte, opts ImportOptions) scResult {
	t.Helper()
	return importLevel(t, data, LevelStrict, opts)
}

func hasDiag(diags []Diagnostic, sub string) int {
	n := 0
	for _, d := range diags {
		if strings.Contains(d.Msg, sub) {
			n++
		}
	}
	return n
}

// baselineSteps is session S: hello, greeting, login, then three domain:check exchanges.
func baselineSteps() []fxStep {
	steps := []fxStep{
		{true, eppFrames(fxHello)},
		{false, eppFrames(fxGreeting)},
		{true, eppFrames(fxLogin)},
		{false, eppFrames(fxLoginOK)},
	}
	for _, n := range []string{"a.example", "b.example", "c.example"} {
		steps = append(steps, fxStep{true, eppFrames(fxCheck(n))}, fxStep{false, eppFrames(fxCheckOK(n))})
	}
	return steps
}

// fxStream builds the packets of a conversation. Every step is split by split (nil: one segment)
// and each segment is one packet; segment j of step i is stamped start+i*10ms+j*1us. With syn,
// both directions open with a SYN and data starts at ISN+1.
func fxStream(client, server string, start time.Time, syn bool, steps []fxStep, split func(i int, p []byte) [][]byte) []fxPkt {
	var out []fxPkt
	cseq, sseq := uint32(1000), uint32(5000)
	if syn {
		out = append(out,
			fxPkt{Src: client, Dst: server, Seq: cseq, SYN: true, TS: start.Add(-20 * time.Millisecond)},
			fxPkt{Src: server, Dst: client, Seq: sseq, SYN: true, TS: start.Add(-10 * time.Millisecond)})
		cseq++
		sseq++
	}
	for i, s := range steps {
		segs := [][]byte{s.payload}
		if split != nil {
			segs = split(i, s.payload)
		}
		for j, sg := range segs {
			p := fxPkt{Payload: sg, TS: start.Add(time.Duration(i)*10*time.Millisecond + time.Duration(j)*time.Microsecond)}
			if s.fromClient {
				p.Src, p.Dst, p.Seq = client, server, cseq
				cseq += uint32(len(sg))
			} else {
				p.Src, p.Dst, p.Seq = server, client, sseq
				sseq += uint32(len(sg))
			}
			out = append(out, p)
		}
	}
	return out
}

func eth(t *testing.T, pk []fxPkt) []byte {
	t.Helper()
	return buildPcap(t, layers.LinkTypeEthernet, false, false, pk)
}

func dropWhere(pk []fxPkt, f func(fxPkt) bool) []fxPkt {
	var out []fxPkt
	for _, p := range pk {
		if !f(p) {
			out = append(out, p)
		}
	}
	return out
}

func payloadIs(b []byte) func(fxPkt) bool {
	return func(p fxPkt) bool { return bytes.Equal(p.Payload, b) }
}

// rawPcap writes a classic little-endian pcap with pre-built link frames.
func rawPcap(t *testing.T, link layers.LinkType, frames [][]byte, ts []time.Time) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := pcapgo.NewWriter(&buf)
	require.NoError(t, w.WriteFileHeader(65535, link))
	for i, f := range frames {
		require.NoError(t, w.WritePacket(gopacket.CaptureInfo{Timestamp: ts[i], CaptureLength: len(f), Length: len(f)}, f))
	}
	return buf.Bytes()
}

// nullPcap writes pk with a 4-byte family header in the given byte order and link type.
func nullPcap(t *testing.T, link layers.LinkType, order binary.ByteOrder, family uint32, pk []fxPkt) []byte {
	t.Helper()
	var frames [][]byte
	var ts []time.Time
	for _, p := range pk {
		h := make([]byte, 4)
		order.PutUint32(h, family)
		frames = append(frames, append(h, fxFrame(t, layers.LinkTypeRaw, p)...))
		ts = append(ts, p.TS)
	}
	return rawPcap(t, link, frames, ts)
}

func baselineCapture(t *testing.T) ([]fxPkt, scResult) {
	t.Helper()
	pk := fxStream(scClient, scServer, fxT0, false, baselineSteps(), nil)
	res := importAll(t, eth(t, pk), ImportOptions{})
	require.NoError(t, res.err)
	require.Empty(t, res.diags)
	require.Equal(t, 3, res.st.Recorded)
	return pk, res
}

func TestScenarioSegmentation(t *testing.T) {
	_, base := baselineCapture(t)
	chk := eppFrames(fxCheck("b.example"))
	tests := []struct {
		name  string
		split func(i int, p []byte) [][]byte
	}{
		{"one segment per frame", nil},
		{"one byte segments", func(_ int, p []byte) [][]byte {
			if !bytes.Equal(p, chk) {
				return [][]byte{p}
			}
			var out [][]byte
			for k := range p {
				out = append(out, p[k:k+1])
			}
			return out
		}},
		{"header split 2+2", func(_ int, p []byte) [][]byte { return segment(p, 2, 2) }},
		{"split mid payload", func(_ int, p []byte) [][]byte { return segment(p, 4, 17, 50) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := importAll(t, eth(t, fxStream(scClient, scServer, fxT0, false, baselineSteps(), tc.split)), ImportOptions{})
			require.NoError(t, res.err)
			assert.Empty(t, res.diags)
			assert.Equal(t, base.exch, res.exch)
		})
	}

	t.Run("two frames merged in one segment", func(t *testing.T) {
		// the client sends hello and login back to back, before the greeting arrives
		steps := baselineSteps()
		merged := []fxStep{{true, append(append([]byte(nil), steps[0].payload...), steps[2].payload...)}, steps[1], steps[3]}
		merged = append(merged, steps[4:]...)
		res := importAll(t, eth(t, fxStream(scClient, scServer, fxT0, false, merged, nil)), ImportOptions{})
		require.NoError(t, res.err)
		assert.Empty(t, res.diags)
		assert.Equal(t, base.exch, res.exch)
		assert.Equal(t, base.out, res.out)
	})
}

func TestScenarioReassembly(t *testing.T) {
	_, base := baselineCapture(t)
	split := func(_ int, p []byte) [][]byte { return segment(p, len(p)/3, len(p)/3) }
	// every packet after the two SYNs keeps its own timestamp; only file order changes
	pk := fxStream(scClient, scServer, fxT0, true, baselineSteps(), split)
	data, syns := pk[2:], pk[:2]

	t.Run("syn present", func(t *testing.T) {
		res := importAll(t, eth(t, pk), ImportOptions{})
		require.NoError(t, res.err)
		assert.Empty(t, res.diags)
		assert.Equal(t, base.exch, res.exch)
	})
	t.Run("out of order", func(t *testing.T) {
		sh := append([]fxPkt(nil), data...)
		for i := 0; i+2 < len(sh); i += 3 {
			sh[i], sh[i+2] = sh[i+2], sh[i]
		}
		res := importAll(t, eth(t, append(append([]fxPkt(nil), syns...), sh...)), ImportOptions{})
		require.NoError(t, res.err)
		assert.Empty(t, res.diags)
		assert.Equal(t, base.exch, res.exch)
	})
	t.Run("duplicated segments", func(t *testing.T) {
		var dup []fxPkt
		for _, p := range pk {
			dup = append(dup, p, p)
		}
		res := importAll(t, eth(t, dup), ImportOptions{})
		require.NoError(t, res.err)
		assert.Empty(t, res.diags)
		assert.Equal(t, base.exch, res.exch)
	})
	t.Run("overlapping retransmit", func(t *testing.T) {
		var out []fxPkt
		for i, p := range pk {
			out = append(out, p)
			if i > 1 && i+1 < len(pk) && pk[i+1].Src == p.Src && len(pk[i+1].Payload) > 0 {
				// resend p plus the first bytes of the next segment from the same sender
				ov := p
				extra := pk[i+1].Payload
				if len(extra) > 3 {
					extra = extra[:3]
				}
				ov.Payload = append(append([]byte(nil), p.Payload...), extra...)
				out = append(out, ov)
			}
		}
		res := importAll(t, eth(t, out), ImportOptions{})
		require.NoError(t, res.err)
		assert.Equal(t, base.exch, res.exch)
	})
	t.Run("mid-session start without SYN", func(t *testing.T) {
		res := importAll(t, eth(t, data), ImportOptions{})
		require.NoError(t, res.err)
		assert.Equal(t, base.exch, res.exch)
	})
	t.Run("port reuse after FIN", func(t *testing.T) {
		first := fxStream(scClient, scServer, fxT0, true, baselineSteps(), nil)
		var cbytes, sbytes int
		for _, s := range baselineSteps() {
			if s.fromClient {
				cbytes += len(s.payload)
			} else {
				sbytes += len(s.payload)
			}
		}
		end := first[len(first)-1].TS
		// a connection is only replaced once both directions are closed
		fins := []fxPkt{
			{Src: scClient, Dst: scServer, Seq: 1001 + uint32(cbytes), FIN: true, TS: end.Add(time.Millisecond)},
			{Src: scServer, Dst: scClient, Seq: 5001 + uint32(sbytes), FIN: true, TS: end.Add(2 * time.Millisecond)},
		}
		second := fxStream(scClient, scServer, fxT0.Add(time.Minute), true, baselineSteps(), nil)
		res := importAll(t, eth(t, append(append(first, fins...), second...)), ImportOptions{})
		require.NoError(t, res.err)
		assert.Len(t, res.rep.Flows, 2)
		assert.Equal(t, 6, res.st.Recorded)
	})
}

func TestScenarioLinkTypes(t *testing.T) {
	_, base := baselineCapture(t)
	pk := fxStream(scClient, scServer, fxT0, false, baselineSteps(), nil)
	pk6 := fxStream("[2001:db8::1]:50000", "[2001:db8::2]:700", fxT0, false, baselineSteps(), nil)
	vlan := append([]fxPkt(nil), pk...)
	for i := range vlan {
		vlan[i].VLAN = true
	}
	tests := []struct {
		name string
		data []byte
	}{
		{"ethernet", eth(t, pk)},
		{"vlan", eth(t, vlan)},
		{"ipv6", eth(t, pk6)},
		{"linux sll", buildPcap(t, layers.LinkTypeLinuxSLL, false, false, pk)},
		{"linux sll2", buildPcap(t, layers.LinkTypeLinuxSLL2, false, false, pk)},
		{"null little endian", nullPcap(t, layers.LinkTypeNull, binary.LittleEndian, 2, pk)},
		{"null big endian", nullPcap(t, layers.LinkTypeNull, binary.BigEndian, 2, pk)},
		{"null ipv6 bsd family", nullPcap(t, layers.LinkTypeNull, binary.LittleEndian, 30, pk6)},
		{"loop", buildPcap(t, layers.LinkTypeLoop, false, false, pk)},
		{"raw ip", buildPcap(t, layers.LinkTypeRaw, false, false, pk)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := importAll(t, tc.data, ImportOptions{})
			require.NoError(t, res.err)
			assert.Empty(t, res.diags)
			assert.Equal(t, 3, res.st.Recorded)
			if tc.name != "ipv6" && tc.name != "null ipv6 bsd family" {
				assert.Equal(t, base.exch, res.exch)
			}
		})
	}
	t.Run("unsupported link type", func(t *testing.T) {
		var frames [][]byte
		var ts []time.Time
		for _, p := range pk {
			frames = append(frames, fxFrame(t, layers.LinkTypeRaw, p))
			ts = append(ts, p.TS)
		}
		res := importAll(t, rawPcap(t, layers.LinkType(147), frames, ts), ImportOptions{})
		require.NoError(t, res.err)
		assert.Zero(t, res.st.Recorded)
		assert.Equal(t, 1, hasDiag(res.diags, "unsupported link type 147"))
		assert.Len(t, res.diags, 1)
	})
}

func TestScenarioFormats(t *testing.T) {
	_, base := baselineCapture(t)
	pk := fxStream(scClient, scServer, fxT0, false, baselineSteps(), nil)
	for _, c := range []struct {
		name    string
		be, nan bool
	}{{"LE micro", false, false}, {"LE nano", false, true}, {"BE micro", true, false}, {"BE nano", true, true}} {
		t.Run("pcap "+c.name, func(t *testing.T) {
			res := importAll(t, buildPcap(t, layers.LinkTypeEthernet, c.be, c.nan, pk), ImportOptions{Format: "pcap"})
			require.NoError(t, res.err)
			assert.Empty(t, res.diags)
			assert.Equal(t, base.exch, res.exch)
		})
	}
	t.Run("pcapng single interface", func(t *testing.T) {
		res := importAll(t, buildPcapng(t, []layers.LinkType{layers.LinkTypeEthernet}, pk), ImportOptions{})
		require.NoError(t, res.err)
		assert.Empty(t, res.diags)
		assert.Equal(t, base.exch, res.exch)
	})
	t.Run("pcapng two interfaces", func(t *testing.T) {
		a := plainSession("10.0.0.1:50000", scServer, fxT0)
		b := plainSession("10.0.0.3:50001", scServer, fxT0.Add(time.Second))
		for i := range b {
			b[i].Iface = 1
		}
		res := importAll(t, buildPcapng(t, []layers.LinkType{layers.LinkTypeEthernet, layers.LinkTypeLinuxSLL2}, append(a, b...)), ImportOptions{})
		require.NoError(t, res.err)
		assert.Empty(t, res.diags)
		assert.Equal(t, 2, res.st.Recorded)
		assert.Len(t, res.rep.Flows, 2)
	})
	t.Run("gzip", func(t *testing.T) {
		var gz bytes.Buffer
		zw := gzip.NewWriter(&gz)
		_, _ = zw.Write(eth(t, pk))
		require.NoError(t, zw.Close())
		for _, f := range []string{"pcap", "auto"} {
			_, err := Import(bytes.NewReader(gz.Bytes()), ImportOptions{Format: f}, newImportWriter(t, &bytes.Buffer{}, LevelStrict))
			if f == "pcap" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "compressed capture not supported")
			}
		}
	})
	t.Run("random bytes", func(t *testing.T) {
		junk := make([]byte, 64)
		_, _ = rand.New(rand.NewSource(7)).Read(junk)
		junk[0], junk[1] = 0x41, 0x42 // not any capture magic
		_, err := Import(bytes.NewReader(junk), ImportOptions{Format: "pcap"}, newImportWriter(t, &bytes.Buffer{}, LevelStrict))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not a pcap")
		// auto does not route random bytes to the pcap importer
		_, err = Import(bytes.NewReader(junk), ImportOptions{Format: "auto"}, newImportWriter(t, &bytes.Buffer{}, LevelStrict))
		if err != nil {
			assert.NotContains(t, err.Error(), "pcap")
		}
	})
}

func TestScenarioGapsAndPartial(t *testing.T) {
	_, base := baselineCapture(t)
	steps := baselineSteps()
	reqB := eppFrames(fxCheck("b.example"))
	respC := eppFrames(fxCheckOK("c.example"))
	// a and c survive, b is lost
	wantAC := func(t *testing.T, res scResult) {
		t.Helper()
		require.NoError(t, res.err)
		assert.Equal(t, 2, res.st.Recorded)
		assert.Contains(t, res.exch, "a.example")
		assert.Contains(t, res.exch, "c.example")
		assert.NotContains(t, res.exch, "b.example")
	}

	t.Run("lost middle segment", func(t *testing.T) {
		pk := dropWhere(fxStream(scClient, scServer, fxT0, false, steps, nil), payloadIs(reqB))
		res := importAll(t, eth(t, pk), ImportOptions{})
		wantAC(t, res)
		assert.GreaterOrEqual(t, hasDiag(res.diags, "gap")+hasDiag(res.diags, "resynchronising"), 1)
	})
	t.Run("lost tail of final response", func(t *testing.T) {
		split := func(_ int, p []byte) [][]byte {
			if bytes.Equal(p, respC) {
				return segment(p, len(p)-10)
			}
			return [][]byte{p}
		}
		pk := fxStream(scClient, scServer, fxT0, false, steps, split)
		pk = pk[:len(pk)-1]
		res := importAll(t, eth(t, pk), ImportOptions{})
		require.NoError(t, res.err)
		assert.Equal(t, 2, res.st.Recorded)
		assert.GreaterOrEqual(t, hasDiag(res.diags, "incomplete frame"), 1)
	})
	t.Run("snaplen truncated", func(t *testing.T) {
		pk := fxStream(scClient, scServer, fxT0, false, steps, nil)
		for i := range pk {
			if bytes.Equal(pk[i].Payload, reqB) {
				pk[i].OrigLen = 14 + 20 + 20 + len(reqB)
				pk[i].Payload = reqB[:40]
			}
		}
		res := importAll(t, eth(t, pk), ImportOptions{})
		wantAC(t, res)
		assert.True(t, res.rep.SnaplenHint)
		assert.Equal(t, 1, res.rep.TruncatedPackets)
	})
	t.Run("capture starts mid frame", func(t *testing.T) {
		hello := eppFrames(fxHello)
		split := func(_ int, p []byte) [][]byte {
			if bytes.Equal(p, hello) {
				return segment(p, 10)
			}
			return [][]byte{p}
		}
		pk := fxStream(scClient, scServer, fxT0, false, steps, split)[1:]
		res := importAll(t, eth(t, pk), ImportOptions{})
		require.NoError(t, res.err)
		assert.Equal(t, base.exch, res.exch)
		assert.Equal(t, 1, hasDiag(res.diags, "resynchronising"))
	})
}

func TestScenarioPrefixedRoot(t *testing.T) {
	const ns = `xmlns:e="urn:ietf:params:xml:ns:epp-1.0"`
	req := `<e:epp ` + ns + `><e:command><e:check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>p.example</domain:name></domain:check></e:check><e:clTRID>pfx-1</e:clTRID></e:command></e:epp>`
	resp := `<e:epp ` + ns + `><e:response><e:result code="1000"><e:msg>ok</e:msg></e:result><e:trID><e:clTRID>pfx-1</e:clTRID><e:svTRID>sv-9</e:svTRID></e:trID></e:response></e:epp>`
	steps := []fxStep{{true, eppFrames(req)}, {false, eppFrames(resp)}}
	res := importAll(t, eth(t, fxStream(scClient, scServer, fxT0, false, steps, nil)), ImportOptions{})
	require.NoError(t, res.err)
	assert.Equal(t, 1, res.st.Recorded)
	assert.Empty(t, res.diags)
}

func TestScenarioFragments(t *testing.T) {
	pk := fxStream(scClient, scServer, fxT0, false, baselineSteps(), nil)
	reqB := eppFrames(fxCheck("b.example"))
	var frames [][]byte
	var ts []time.Time
	for _, p := range pk {
		f := fxFrame(t, layers.LinkTypeEthernet, p)
		if bytes.Equal(p.Payload, reqB) {
			f[14+6] |= 0x20 // more fragments
		}
		frames = append(frames, f)
		ts = append(ts, p.TS)
	}
	res := importAll(t, rawPcap(t, layers.LinkTypeEthernet, frames, ts), ImportOptions{})
	require.NoError(t, res.err)
	assert.Equal(t, 1, hasDiag(res.diags, "IP fragments skipped (not reassembled): 1 packets"))
	assert.Equal(t, 1, hasDiag(res.diags, "IP fragment"))
	assert.Equal(t, 2, res.st.Recorded)
}

func TestScenarioRepeatedGreetings(t *testing.T) {
	g2 := strings.ReplaceAll(fxGreeting, "urn:ietf:params:xml:ns:secDNS-1.1", "urn:example:second-ext")
	mk := func(client, greeting string, start time.Time) []fxPkt {
		return fxStream(client, scServer, start, false, []fxStep{
			{false, eppFrames(greeting)},
			{true, eppFrames(fxCheck("g.example"))},
			{false, eppFrames(fxCheckOK("g.example"))},
		}, nil)
	}
	// flow 2's greeting (t0+5ms) still precedes the first exchange (t0+10ms)
	a := mk("10.0.0.1:50000", fxGreeting, fxT0)
	b := mk("10.0.0.3:50001", g2, fxT0.Add(5*time.Millisecond))
	res := importAll(t, eth(t, sortPkts(append(a, b...))), ImportOptions{})
	require.NoError(t, res.err)
	assert.Equal(t, 2, res.st.Recorded)
	// last greeting before the first exchange wins (Writer.SetExtURIs semantics)
	assert.Contains(t, res.out, "urn:example:second-ext")
	assert.NotContains(t, res.out, "secDNS-1.1")
}

func TestScenarioDirectionByContent(t *testing.T) {
	_, base := baselineCapture(t)
	// server owns the ephemeral port, client owns 700, and the first TCP packet is the greeting
	swapped := fxStream(scServer, scClient, fxT0, false, baselineSteps(), nil)
	for i := range swapped {
		swapped[i].Src, swapped[i].Dst = swapped[i].Dst, swapped[i].Src
	}
	res := importAll(t, eth(t, swapped), ImportOptions{})
	require.NoError(t, res.err)
	assert.Equal(t, base.exch, res.exch)
	first := fxStream(scClient, scServer, fxT0, false, append([]fxStep{{false, eppFrames(fxGreeting)}}, baselineSteps()[2:]...), nil)
	res = importAll(t, eth(t, first), ImportOptions{})
	require.NoError(t, res.err)
	assert.Equal(t, base.exch, res.exch)
}

func TestScenarioRedaction(t *testing.T) {
	create := `<epp ` + fxNS + `><command><create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>r.example</domain:name><domain:authInfo><domain:pw>fake-authinfo-77</domain:pw></domain:authInfo></domain:create></create><clTRID>r-1</clTRID></command></epp>`
	createOK := `<epp ` + fxNS + `><response><result code="1000"><msg>ok</msg></result><trID><clTRID>r-1</clTRID><svTRID>s-1</svTRID></trID></response></epp>`
	steps := append(baselineSteps()[:4], fxStep{true, eppFrames(create)}, fxStep{false, eppFrames(createOK)}, fxStep{true, eppFrames(fxCheck("b.example"))}, fxStep{false, eppFrames(fxCheckOK("b.example"))})
	secrets := []string{"fake-secret-pw", "fake-authinfo-77"}
	pk := fxStream(scClient, scServer, fxT0, false, steps, nil)
	damaged := dropWhere(pk, payloadIs(eppFrames(fxLoginOK)))
	create1 := eppFrames(create)
	for _, c := range []struct {
		name string
		pk   []fxPkt
	}{{"clean", pk}, {"damaged", dropWhere(pk, payloadIs(create1))}, {"damaged login", damaged}} {
		t.Run(c.name, func(t *testing.T) {
			res := importAll(t, eth(t, c.pk), ImportOptions{})
			text := res.out + strings.Join(diagMsgs(res.diags), "\n")
			for _, f := range res.rep.Flows {
				text += f.Endpoints + f.Status
			}
			for _, s := range secrets {
				assert.NotContains(t, text, s)
			}
			// writer at level none still never puts bodies into diagnostics
			none := importLevel(t, eth(t, c.pk), LevelNone, ImportOptions{})
			dt := strings.Join(diagMsgs(none.diags), "\n")
			for _, s := range secrets {
				assert.NotContains(t, dt, s)
			}
			assert.NotContains(t, dt, "<epp")
		})
	}
}

func TestScenarioTLSAndGarbage(t *testing.T) {
	hello := []byte{0x16, 0x03, 0x01, 0x00, 0x05, 0x01, 0, 0, 1, 0}
	shello := []byte{0x16, 0x03, 0x03, 0x00, 0x05, 0x02, 0, 0, 1, 0}
	appData := []byte{0x17, 0x03, 0x03, 0x00, 0x05, 1, 2, 3, 4, 5}
	for _, c := range []struct {
		name  string
		steps []fxStep
	}{
		{"client hello only", []fxStep{{true, hello}}},
		{"server hello only", []fxStep{{false, shello}}},
		{"application data only", []fxStep{{true, appData}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := importAll(t, eth(t, fxStream(scClient, scServer, fxT0, false, c.steps, nil)), ImportOptions{})
			require.ErrorIs(t, res.err, ErrTLSCapture)
			assert.Zero(t, hasDiag(res.diags, "not EPP"))
		})
	}
	t.Run("garbage flow", func(t *testing.T) {
		g := []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")
		res := importAll(t, eth(t, fxStream(scClient, scServer, fxT0, false, []fxStep{{true, g}, {false, []byte("HTTP/1.1 400 Bad\r\n\r\n")}}, nil)), ImportOptions{})
		require.NoError(t, res.err)
		require.Len(t, res.rep.Flows, 1)
		assert.Equal(t, "not EPP (skipped)", res.rep.Flows[0].Status)
	})
	t.Run("tls flow has no not-EPP diagnostics", func(t *testing.T) {
		pk := sortPkts(append(fxStream(scClient, scServer, fxT0, false, []fxStep{{true, hello}, {false, shello}, {true, appData}}, nil),
			fxStream("10.0.0.3:50001", scServer, fxT0, false, baselineSteps(), nil)...))
		res := importAll(t, eth(t, pk), ImportOptions{})
		require.NoError(t, res.err)
		assert.Zero(t, hasDiag(res.diags, "not EPP"))
		assert.Equal(t, 3, res.st.Recorded)
	})
}
