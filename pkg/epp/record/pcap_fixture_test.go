//go:build unit

package record

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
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

// fxPkt describes one synthetic TCP packet.
type fxPkt struct {
	Link     layers.LinkType // default Ethernet
	Src, Dst string          // "10.0.0.1:50000"; IPv6 literal "[2001:db8::1]:50000" selects IPv6
	Seq      uint32
	SYN, FIN bool
	RST      bool
	Payload  []byte
	TS       time.Time
	VLAN     bool
	OrigLen  int // >0 and > len(frame): record caplen < len
	Iface    int // pcapng only
}

const (
	fxNS = `xmlns="urn:ietf:params:xml:ns:epp-1.0"`

	fxHello    = `<epp ` + fxNS + `><hello/></epp>`
	fxGreeting = `<epp ` + fxNS + `><greeting><svID>fx</svID><svcMenu><version>1.0</version><lang>en</lang><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI><svcExtension><extURI>urn:ietf:params:xml:ns:secDNS-1.1</extURI></svcExtension></svcMenu></greeting></epp>`
	fxLogin    = `<epp ` + fxNS + `><command><login><clID>fx-user</clID><pw>fake-secret-pw</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login><clTRID>fx-login</clTRID></command></epp>`
	fxLoginOK  = `<epp ` + fxNS + `><response><result code="1000"><msg>ok</msg></result><trID><clTRID>fx-login</clTRID><svTRID>sv-1</svTRID></trID></response></epp>`
)

func fxCheck(name string) string {
	return `<epp ` + fxNS + `><command><check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` + name + `</domain:name></domain:check></check><clTRID>chk-` + name + `</clTRID></command></epp>`
}

func fxCheckOK(name string) string {
	return `<epp ` + fxNS + `><response><result code="1000"><msg>ok</msg></result><resData><domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:cd><domain:name avail="1">` + name + `</domain:name></domain:cd></domain:chkData></resData><trID><clTRID>chk-` + name + `</clTRID><svTRID>sv-2</svTRID></trID></response></epp>`
}

// eppFrames concatenates RFC 5734 frames of docs.
func eppFrames(docs ...string) []byte {
	var b bytes.Buffer
	for _, d := range docs {
		if err := frame.WriteFrame(&b, []byte(d)); err != nil {
			panic(err)
		}
	}
	return b.Bytes()
}

// segment splits payload at the given chunk sizes; the remainder is the last chunk.
func segment(payload []byte, sizes ...int) [][]byte {
	var out [][]byte
	for _, n := range sizes {
		if n > len(payload) {
			n = len(payload)
		}
		out = append(out, payload[:n])
		payload = payload[n:]
	}
	if len(payload) > 0 {
		out = append(out, payload)
	}
	return out
}

func fxAddr(t testing.TB, s string) (net.IP, uint16) {
	t.Helper()
	h, p, err := net.SplitHostPort(s)
	require.NoError(t, err)
	port, err := strconv.Atoi(p)
	require.NoError(t, err)
	ip := net.ParseIP(h)
	require.NotNil(t, ip)
	return ip, uint16(port)
}

// fxFrame serialises p into link-layer bytes.
func fxFrame(t testing.TB, link layers.LinkType, p fxPkt) []byte {
	t.Helper()
	sip, sport := fxAddr(t, p.Src)
	dip, dport := fxAddr(t, p.Dst)
	v6 := strings.HasPrefix(p.Src, "[")
	tcp := &layers.TCP{SrcPort: layers.TCPPort(sport), DstPort: layers.TCPPort(dport), Seq: p.Seq, SYN: p.SYN, FIN: p.FIN, RST: p.RST, ACK: !p.SYN, Window: 65535}
	var ip gopacket.SerializableLayer
	var proto uint16
	if v6 {
		ip6 := &layers.IPv6{Version: 6, NextHeader: layers.IPProtocolTCP, HopLimit: 64, SrcIP: sip, DstIP: dip}
		require.NoError(t, tcp.SetNetworkLayerForChecksum(ip6))
		ip, proto = ip6, 0x86dd
	} else {
		ip4 := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: sip.To4(), DstIP: dip.To4()}
		require.NoError(t, tcp.SetNetworkLayerForChecksum(ip4))
		ip, proto = ip4, 0x0800
	}
	opts := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}
	ipBuf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(ipBuf, opts, ip, tcp, gopacket.Payload(p.Payload)))
	ipBytes := ipBuf.Bytes()

	switch link {
	case layers.LinkTypeRaw:
		return ipBytes
	case layers.LinkTypeNull:
		fam := uint32(2)
		if v6 {
			fam = 10
		}
		h := make([]byte, 4)
		binary.LittleEndian.PutUint32(h, fam)
		return append(h, ipBytes...)
	case layers.LinkTypeLoop:
		fam := uint32(2)
		if v6 {
			fam = 10
		}
		h := make([]byte, 4)
		binary.BigEndian.PutUint32(h, fam)
		return append(h, ipBytes...)
	case layers.LinkTypeLinuxSLL:
		h := make([]byte, 16)
		binary.BigEndian.PutUint16(h[2:], 1)
		binary.BigEndian.PutUint16(h[4:], 6)
		binary.BigEndian.PutUint16(h[14:], proto)
		return append(h, ipBytes...)
	case layers.LinkTypeLinuxSLL2:
		h := make([]byte, 20)
		binary.BigEndian.PutUint16(h[0:], proto)
		binary.BigEndian.PutUint16(h[8:], 1)
		h[11] = 6
		return append(h, ipBytes...)
	case layers.LinkTypeEthernet:
		eth := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}}
		var ls []gopacket.SerializableLayer
		if p.VLAN {
			eth.EthernetType = layers.EthernetTypeDot1Q
			et := layers.EthernetTypeIPv4
			if v6 {
				et = layers.EthernetTypeIPv6
			}
			ls = []gopacket.SerializableLayer{eth, &layers.Dot1Q{VLANIdentifier: 7, Type: et}}
		} else {
			eth.EthernetType = layers.EthernetTypeIPv4
			if v6 {
				eth.EthernetType = layers.EthernetTypeIPv6
			}
			ls = []gopacket.SerializableLayer{eth}
		}
		ls = append(ls, gopacket.Payload(ipBytes))
		b := gopacket.NewSerializeBuffer()
		require.NoError(t, gopacket.SerializeLayers(b, gopacket.SerializeOptions{}, ls...))
		return b.Bytes()
	default:
		t.Fatalf("fixture: unsupported link %d", link)
		return nil
	}
}

func fxCI(data []byte, p fxPkt) gopacket.CaptureInfo {
	l := len(data)
	if p.OrigLen > l {
		l = p.OrigLen
	}
	return gopacket.CaptureInfo{Timestamp: p.TS, CaptureLength: len(data), Length: l}
}

// buildPcap writes a classic pcap. Packets with Link != 0 override the header link type only when
// equal; all packets are encoded with link (callers use one link type per file).
func buildPcap(t testing.TB, link layers.LinkType, bigEndian, nano bool, pkts []fxPkt) []byte {
	t.Helper()
	var buf bytes.Buffer
	if !bigEndian {
		var w *pcapgo.Writer
		if nano {
			w = pcapgo.NewWriterNanos(&buf)
		} else {
			w = pcapgo.NewWriter(&buf)
		}
		require.NoError(t, w.WriteFileHeader(65535, link))
		for _, p := range pkts {
			data := fxFrame(t, link, p)
			require.NoError(t, w.WritePacket(fxCI(data, p), data))
		}
		return buf.Bytes()
	}
	be := binary.BigEndian
	hdr := make([]byte, 24)
	if nano {
		be.PutUint32(hdr[0:], 0xa1b23c4d)
	} else {
		be.PutUint32(hdr[0:], 0xa1b2c3d4)
	}
	be.PutUint16(hdr[4:], 2)
	be.PutUint16(hdr[6:], 4)
	be.PutUint32(hdr[16:], 65535)
	be.PutUint32(hdr[20:], uint32(link))
	buf.Write(hdr)
	for _, p := range pkts {
		data := fxFrame(t, link, p)
		ci := fxCI(data, p)
		rec := make([]byte, 16)
		be.PutUint32(rec[0:], uint32(p.TS.Unix()))
		if nano {
			be.PutUint32(rec[4:], uint32(p.TS.Nanosecond()))
		} else {
			be.PutUint32(rec[4:], uint32(p.TS.Nanosecond()/1000))
		}
		be.PutUint32(rec[8:], uint32(ci.CaptureLength))
		be.PutUint32(rec[12:], uint32(ci.Length))
		buf.Write(rec)
		buf.Write(data)
	}
	return buf.Bytes()
}

// buildPcapng writes a pcapng with one interface per ifaceLinks entry; Iface selects the interface.
func buildPcapng(t testing.TB, ifaceLinks []layers.LinkType, pkts []fxPkt) []byte {
	t.Helper()
	require.NotEmpty(t, ifaceLinks)
	var buf bytes.Buffer
	first := pcapgo.DefaultNgInterface
	first.LinkType = ifaceLinks[0]
	w, err := pcapgo.NewNgWriterInterface(&buf, first, pcapgo.DefaultNgWriterOptions)
	require.NoError(t, err)
	for i, lt := range ifaceLinks[1:] {
		intf := pcapgo.DefaultNgInterface
		intf.Name = fmt.Sprintf("intf%d", i+1)
		intf.LinkType = lt
		_, err := w.AddInterface(intf)
		require.NoError(t, err)
	}
	for _, p := range pkts {
		data := fxFrame(t, ifaceLinks[p.Iface], p)
		ci := fxCI(data, p)
		ci.InterfaceIndex = p.Iface
		require.NoError(t, w.WritePacket(ci, data))
	}
	require.NoError(t, w.Flush())
	return buf.Bytes()
}

func fxPorts(t *testing.T, link layers.LinkType, data []byte, pkt pcapPacket) (tcpSegment, bool) {
	t.Helper()
	_ = link
	_ = data
	seg, ok, reason := newPcapDecoder().decode(pkt)
	require.Empty(t, reason)
	return seg, ok
}

func TestFixtureRoundTrip(t *testing.T) {
	ts := time.Unix(1_700_000_000, 0).UTC()
	payload := []byte("hello-payload")
	mk := func(seq uint32) fxPkt {
		return fxPkt{Src: "10.0.0.1:50000", Dst: "10.0.0.2:700", Seq: seq, Payload: payload, TS: ts}
	}
	readAll := func(b []byte) []pcapPacket {
		src, err := openPcap(bufio.NewReader(bytes.NewReader(b)))
		require.NoError(t, err)
		var out []pcapPacket
		for {
			p, err := src.next()
			if errors.Is(err, io.EOF) {
				return out
			}
			require.NoError(t, err)
			out = append(out, p)
		}
	}
	check := func(p pcapPacket, wantLink layers.LinkType) {
		assert.Equal(t, wantLink, p.link)
		seg, ok := fxPorts(t, p.link, p.data, p)
		require.True(t, ok)
		assert.Equal(t, uint16(50000), seg.srcPort)
		assert.Equal(t, uint16(700), seg.dstPort)
		assert.Equal(t, payload, seg.tcp.Payload)
	}

	t.Run("ethernet", func(t *testing.T) {
		pk := readAll(buildPcap(t, layers.LinkTypeEthernet, false, false, []fxPkt{mk(1), mk(14), mk(27)}))
		require.Len(t, pk, 3)
		for _, p := range pk {
			check(p, layers.LinkTypeEthernet)
		}
	})
	t.Run("sll2", func(t *testing.T) {
		pk := readAll(buildPcap(t, layers.LinkTypeLinuxSLL2, false, true, []fxPkt{mk(1)}))
		require.Len(t, pk, 1)
		check(pk[0], layers.LinkTypeLinuxSLL2)
	})
	t.Run("sll", func(t *testing.T) {
		pk := readAll(buildPcap(t, layers.LinkTypeLinuxSLL, true, false, []fxPkt{mk(1)}))
		require.Len(t, pk, 1)
		check(pk[0], layers.LinkTypeLinuxSLL)
	})
	t.Run("null", func(t *testing.T) {
		pk := readAll(buildPcap(t, layers.LinkTypeNull, false, false, []fxPkt{mk(1)}))
		require.Len(t, pk, 1)
		check(pk[0], layers.LinkTypeNull)
	})
	t.Run("raw ipv6", func(t *testing.T) {
		p := fxPkt{Src: "[2001:db8::1]:50000", Dst: "[2001:db8::2]:700", Seq: 1, Payload: payload, TS: ts}
		pk := readAll(buildPcap(t, layers.LinkTypeRaw, false, false, []fxPkt{p}))
		require.Len(t, pk, 1)
		check(pk[0], layers.LinkTypeRaw)
	})
	t.Run("pcapng mixed links", func(t *testing.T) {
		a, b := mk(1), mk(14)
		b.Iface = 1
		pk := readAll(buildPcapng(t, []layers.LinkType{layers.LinkTypeEthernet, layers.LinkTypeLinuxSLL2}, []fxPkt{a, b}))
		require.Len(t, pk, 2)
		check(pk[0], layers.LinkTypeEthernet)
		check(pk[1], layers.LinkTypeLinuxSLL2)
	})
	t.Run("gzip rejected", func(t *testing.T) {
		_, err := openPcap(bufio.NewReader(bytes.NewReader([]byte{0x1f, 0x8b, 8, 0, 0, 0})))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "compressed capture not supported")
	})
	t.Run("magic", func(t *testing.T) {
		for _, m := range [][]byte{{0xd4, 0xc3, 0xb2, 0xa1}, {0xa1, 0xb2, 0xc3, 0xd4}, {0x4d, 0x3c, 0xb2, 0xa1}, {0xa1, 0xb2, 0x3c, 0x4d}, {0x0a, 0x0d, 0x0d, 0x0a}} {
			assert.True(t, isPcapMagic(m))
		}
		assert.False(t, isPcapMagic([]byte{0, 0, 0, 0x20}))
	})
}
