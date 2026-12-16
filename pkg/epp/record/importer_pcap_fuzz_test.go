//go:build unit

package record

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket/layers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memDelta returns the bytes allocated while f ran.
func memDelta(f func()) uint64 {
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

func pcapHeaderLE(link layers.LinkType) []byte {
	h := make([]byte, 24)
	binary.LittleEndian.PutUint32(h[0:], 0xa1b2c3d4)
	binary.LittleEndian.PutUint16(h[4:], 2)
	binary.LittleEndian.PutUint16(h[6:], 4)
	binary.LittleEndian.PutUint32(h[16:], 65535)
	binary.LittleEndian.PutUint32(h[20:], uint32(link))
	return h
}

func TestImportPcapBounds(t *testing.T) {
	const mib64 = 64 << 20

	run := func(t *testing.T, data []byte, opts ImportOptions) (scResult, uint64) {
		var res scResult
		d := memDelta(func() { res = importAll(t, data, opts) })
		return res, d
	}

	t.Run("huge caplen", func(t *testing.T) {
		rec := make([]byte, 16)
		binary.LittleEndian.PutUint32(rec[8:], 0xFFFFFFFF)
		binary.LittleEndian.PutUint32(rec[12:], 0xFFFFFFFF)
		data := append(append(pcapHeaderLE(layers.LinkTypeEthernet), rec...), []byte("only a few real bytes")...)
		res, d := run(t, data, ImportOptions{Format: "pcap"})
		require.NoError(t, res.err)
		assert.Less(t, d, uint64(mib64))
		assert.Equal(t, 1, hasDiag(res.diags, "capture read error"))
	})

	t.Run("huge announced frame", func(t *testing.T) {
		bad := []byte{0xFF, 0xFF, 0xFF, 0xF0}
		bad = append(bad, bytes.Repeat([]byte("x"), 200)...)
		steps := []fxStep{{true, bad}, {true, eppFrames(fxCheck("a.example"))}, {false, eppFrames(fxCheckOK("a.example"))}}
		res, d := run(t, eth(t, fxStream(scClient, scServer, fxT0, false, steps, nil)), ImportOptions{})
		require.NoError(t, res.err)
		assert.Less(t, d, uint64(mib64))
		assert.GreaterOrEqual(t, hasDiag(res.diags, "resynchronising")+hasDiag(res.diags, "frame"), 1)
		assert.Equal(t, 1, res.st.Recorded)
	})

	t.Run("one byte out-of-order flood", func(t *testing.T) {
		const n = 200000
		pk := make([]fxPkt, 0, n+1)
		pk = append(pk, fxPkt{Src: scClient, Dst: scServer, Seq: 999, SYN: true, TS: fxT0})
		// byte at seq 1000 never arrives; later bytes pile up behind the hole
		for i := 1; i <= n; i++ {
			pk = append(pk, fxPkt{Src: scClient, Dst: scServer, Seq: uint32(1000 + i), Payload: []byte{0x41}, TS: fxT0.Add(time.Duration(i) * time.Microsecond)})
		}
		data := eth(t, pk)
		lim := &pcapLimits{PagesTotal: 256, PagesPerConn: 32, MaxDiags: 50}
		res, d := run(t, data, ImportOptions{limits: lim})
		require.NoError(t, res.err)
		assert.Less(t, d, uint64(mib64))
		assert.LessOrEqual(t, len(res.diags), lim.MaxDiags+1)
	})

	t.Run("many flows", func(t *testing.T) {
		var pk []fxPkt
		for i := 0; i < 10000; i++ {
			src := fmt.Sprintf("10.%d.%d.1:%d", i/250, i%250, 40000+i%1000)
			pk = append(pk, fxPkt{Src: src, Dst: scServer, Seq: 1, Payload: eppFrames(fxHello), TS: fxT0.Add(time.Duration(i) * time.Microsecond)})
		}
		res, d := run(t, eth(t, pk), ImportOptions{limits: &pcapLimits{MaxFlows: 64}})
		require.NoError(t, res.err)
		assert.Less(t, d, uint64(mib64))
		assert.LessOrEqual(t, len(res.rep.Flows), 64)
		assert.Equal(t, 1, hasDiag(res.diags, "flow limit exceeded"))
	})

	t.Run("garbage stream", func(t *testing.T) {
		junk := bytes.Repeat([]byte{0xFF}, 1<<20)
		var pk []fxPkt
		for i := 0; i*1400 < len(junk); i++ {
			end := min((i+1)*1400, len(junk))
			pk = append(pk, fxPkt{Src: scClient, Dst: scServer, Seq: uint32(1 + i*1400), Payload: junk[i*1400 : end], TS: fxT0.Add(time.Duration(i) * time.Millisecond)})
		}
		res, d := run(t, eth(t, pk), ImportOptions{limits: &pcapLimits{MaxFrame: 64 << 10}})
		require.NoError(t, res.err)
		assert.Less(t, d, uint64(8<<20))
		assert.LessOrEqual(t, len(res.diags), 3)
	})

	t.Run("gzip is not read further", func(t *testing.T) {
		r := &limitFailReader{t: t, limit: 4096}
		_, err := Import(r, ImportOptions{Format: "pcap"}, newImportWriter(t, &bytes.Buffer{}, LevelStrict))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "compressed capture not supported")
	})

	t.Run("input cap", func(t *testing.T) {
		var steps []fxStep
		for i := 0; i < 1500; i++ {
			n := fmt.Sprintf("n%d.example", i)
			steps = append(steps, fxStep{true, eppFrames(fxCheck(n))}, fxStep{false, eppFrames(fxCheckOK(n))})
		}
		data := eth(t, fxStream(scClient, scServer, fxT0, false, steps, nil))
		require.Greater(t, len(data), 1<<20)
		res := importAll(t, data, ImportOptions{MaxInput: 1024})
		require.NoError(t, res.err)
		assert.Equal(t, 1, hasDiag(res.diags, "input truncated at 1024 bytes"))
	})

	t.Run("diagnostics flood", func(t *testing.T) {
		resp := eppFrames(`<epp ` + fxNS + `><response><result code="2400"/></response></epp>`)
		var steps []fxStep
		for i := 0; i < 100000; i++ {
			steps = append(steps, fxStep{false, resp})
		}
		lim := &pcapLimits{MaxDiags: 100, MaxDocs: 200000}
		res := importAll(t, eth(t, packBulk(steps)), ImportOptions{limits: lim})
		require.NoError(t, res.err)
		require.Len(t, res.diags, lim.MaxDiags+1)
		assert.Contains(t, res.diags[len(res.diags)-1].Msg, "further diagnostics suppressed")
	})
}

// packBulk puts consecutive same-direction steps into large segments.
func packBulk(steps []fxStep) []fxPkt {
	var all []byte
	for _, s := range steps {
		all = append(all, s.payload...)
	}
	var pk []fxPkt
	for i := 0; i*1400 < len(all); i++ {
		end := min((i+1)*1400, len(all))
		pk = append(pk, fxPkt{Src: scServer, Dst: scClient, Seq: uint32(1 + i*1400), Payload: all[i*1400 : end], TS: fxT0.Add(time.Duration(i) * time.Millisecond)})
	}
	return pk
}

// limitFailReader yields gzip magic then junk and fails the test when over-read.
type limitFailReader struct {
	t     *testing.T
	limit int
	n     int
}

func (r *limitFailReader) Read(p []byte) (int, error) {
	if len(p) > 16 {
		p = p[:16]
	}
	for i := range p {
		p[i] = byte(i)
	}
	if r.n == 0 {
		p[0], p[1] = 0x1f, 0x8b
	}
	r.n += len(p)
	if r.n > r.limit {
		r.t.Fatalf("read %d bytes of a gzip input", r.n)
		return 0, io.ErrUnexpectedEOF
	}
	return len(p), nil
}

func FuzzImportPcap(f *testing.F) {
	pk := fxStream(scClient, scServer, fxT0, false, baselineSteps(), nil)
	f.Add(buildPcap(f, layers.LinkTypeEthernet, false, false, pk))
	f.Add(buildPcapng(f, []layers.LinkType{layers.LinkTypeEthernet}, pk))
	f.Add(buildPcap(f, layers.LinkTypeLinuxSLL2, false, true, pk))
	f.Add(buildPcap(f, layers.LinkTypeEthernet, false, false, fxStream(scClient, scServer, fxT0, false,
		[]fxStep{{true, []byte{0x16, 0x03, 0x01, 0x00, 0x05, 0x01, 0, 0, 1, 0}}}, nil)))
	f.Add(pcapHeaderLE(layers.LinkTypeEthernet)[:10])
	rec := make([]byte, 16)
	binary.LittleEndian.PutUint32(rec[8:], 0xFFFFFFFF)
	f.Add(append(append(pcapHeaderLE(layers.LinkTypeEthernet), rec...), 1, 2, 3))
	f.Add([]byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 1, 2, 3})
	two := append(fxStream("10.0.0.1:50000", scServer, fxT0, false, baselineSteps(), nil),
		fxStream("10.0.0.3:50001", scServer, fxT0.Add(3*time.Millisecond), false, baselineSteps(), nil)...)
	f.Add(buildPcap(f, layers.LinkTypeEthernet, true, true, sortPkts(two)))
	f.Add([]byte(strings.Repeat("\x01\x02\x03\x04\x05\x06\x07\x08", 8)))

	f.Fuzz(func(t *testing.T, data []byte) {
		lim := &pcapLimits{MaxInput: 1 << 20, MaxPackets: 5000, MaxFlows: 64, MaxFrame: 64 << 10,
			MaxDocs: 1000, PagesPerConn: 32, PagesTotal: 256, MaxDiags: 100}
		var buf bytes.Buffer
		w := newImportWriter(t, &buf, LevelStrict)
		var rep PcapReport
		diags, _ := Import(bytes.NewReader(data), ImportOptions{Format: "pcap", Report: &rep, limits: lim}, w)
		assert.LessOrEqual(t, len(diags), lim.MaxDiags+1)
		assert.LessOrEqual(t, len(rep.Flows), lim.MaxFlows)
		assert.LessOrEqual(t, w.Stats().Recorded, lim.MaxDocs)
	})
}
