//go:build unit

package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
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
		{"import", "-o", "x", "--strip-prefix", "(", "a"},
		{"import", "-o", "x", "--port", "70000", "a"}, {"import", "-o", "x", "--port", "abc", "a"},
		{"import", "-o", "x", "--format=frames", "--port", "700", "a"}, {"lint"}, {"lint", "a", "b"}} {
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

// recPcap builds an Ethernet/IPv4/TCP pcap of a fake EPP session 10.0.0.1:50000 -> 10.0.0.2:700.
// Each payload is one packet; truncate cuts the last client payload and marks the packet as snaplen-truncated.
func recPcap(t *testing.T, payloads [][]byte, fromClient []bool, truncate bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := pcapgo.NewWriter(&buf)
	require.NoError(t, w.WriteFileHeader(65535, layers.LinkTypeEthernet))
	cli := net.IPv4(10, 0, 0, 1).To4()
	srv := net.IPv4(10, 0, 0, 2).To4()
	seq := map[bool]uint32{true: 1000, false: 5000}
	ts := time.Unix(1700000000, 0)
	for i, pl := range payloads {
		c := fromClient[i]
		src, dst, sp, dp := cli, srv, layers.TCPPort(50000), layers.TCPPort(700)
		if !c {
			src, dst, sp, dp = srv, cli, dp, sp
		}
		orig := len(pl)
		if truncate && i == len(payloads)-1 {
			pl = pl[:len(pl)/2]
		}
		ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: src, DstIP: dst}
		tcp := &layers.TCP{SrcPort: sp, DstPort: dp, Seq: seq[c], ACK: true, Window: 65535}
		require.NoError(t, tcp.SetNetworkLayerForChecksum(ip))
		eth := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
		sb := gopacket.NewSerializeBuffer()
		require.NoError(t, gopacket.SerializeLayers(sb, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip, tcp, gopacket.Payload(pl)))
		data := sb.Bytes()
		seq[c] += uint32(orig)
		ci := gopacket.CaptureInfo{Timestamp: ts.Add(time.Duration(i) * 10 * time.Millisecond), CaptureLength: len(data), Length: len(data) + (orig - len(pl))}
		require.NoError(t, w.WritePacket(ci, data))
	}
	return buf.Bytes()
}

func recSession(t *testing.T, truncate bool) []byte {
	docs := []string{recLogin, recResp("l1"), recInfo, recResp("c1")}
	if truncate {
		docs = append(docs, recInfo, recResp("c1"))
	}
	var pls [][]byte
	var dirs []bool
	for i, d := range docs {
		pls = append(pls, recFrames(t, d))
		dirs = append(dirs, i%2 == 0)
	}
	return recPcap(t, pls, dirs, truncate)
}

func TestRecordingImportPcap(t *testing.T) {
	in := writeIn(t, recSession(t, false))
	out := filepath.Join(t.TempDir(), "out.yaml")
	code, _, errOut := rec([]string{"import", "--format", "pcap", "-o", out, in}, "")
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, errOut, "flow 1: ")
	assert.Contains(t, errOut, "10.0.0.1:50000 -> 10.0.0.2:700")
	assert.Contains(t, errOut, "1 exchanges")
	assert.Contains(t, errOut, "imported")
	assert.Contains(t, errOut, "imported 1 exchanges, dropped 1 login, skipped 0 (unpaired/garbled), 0 redaction failures")
	if runtime.GOOS != "windows" {
		st, err := os.Stat(out)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), st.Mode().Perm())
	}
	code, _, errOut = rec([]string{"lint", out}, "")
	assert.Equal(t, 0, code, errOut)
	want, err := os.ReadFile(out)
	require.NoError(t, err)

	// stdin and auto produce identical content
	out2 := filepath.Join(t.TempDir(), "out2.yaml")
	code, _, errOut = rec([]string{"import", "--format", "auto", "-o", out2, "-"}, string(recSession(t, false)))
	require.Equal(t, 0, code, errOut)
	got, err := os.ReadFile(out2)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

func TestRecordingImportPcapPorts(t *testing.T) {
	in := writeIn(t, recSession(t, false))
	dir := t.TempDir()
	code, _, errOut := rec([]string{"import", "--port", "3000", "-o", filepath.Join(dir, "a.yaml"), in}, "")
	assert.Equal(t, 1, code, errOut)
	assert.Contains(t, errOut, "error: no exchanges imported")
	code, _, errOut = rec([]string{"import", "--port", "700", "--port", "3000", "-o", filepath.Join(dir, "b.yaml"), in}, "")
	assert.Equal(t, 0, code, errOut)
}

func TestRecordingImportPcapTLS(t *testing.T) {
	hello := []byte{0x16, 0x03, 0x01, 0x00, 0x05, 0x01, 0, 0, 1, 0}
	shello := []byte{0x16, 0x03, 0x03, 0x00, 0x05, 0x02, 0, 0, 1, 0}
	in := writeIn(t, recPcap(t, [][]byte{hello, shello}, []bool{true, false}, false))
	code, _, errOut := rec([]string{"import", "-o", filepath.Join(t.TempDir(), "o.yaml"), in}, "")
	assert.Equal(t, 1, code, errOut)
	assert.Contains(t, errOut, "error:")
	assert.Contains(t, errOut, "proxy mode and --record")
	assert.NotContains(t, errOut, "Wireshark")
}

func TestRecordingImportPcapSnaplen(t *testing.T) {
	in := writeIn(t, recSession(t, true))
	code, _, errOut := rec([]string{"import", "-o", filepath.Join(t.TempDir(), "o.yaml"), in}, "")
	assert.Equal(t, 0, code, errOut)
	assert.Equal(t, 1, strings.Count(errOut, "capture truncated by snaplen; re-capture with -s 0"))
}

func TestRecordingUsageMentionsPcap(t *testing.T) {
	_, _, errOut := rec(nil, "")
	assert.Contains(t, errOut, "auto|frames|xml|pcap")
	assert.Contains(t, errOut, "--port")
}
