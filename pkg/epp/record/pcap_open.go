package record

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
)

// pcapPacket is one captured packet with its link type.
type pcapPacket struct {
	data []byte
	ci   gopacket.CaptureInfo
	link layers.LinkType
}

// pcapSource yields packets until io.EOF.
type pcapSource interface {
	next() (pcapPacket, error)
}

var errCompressedCapture = errors.New("record: compressed capture not supported; gunzip it first")

// isPcapMagic reports whether p starts with a classic pcap (either byte order, micro or nano)
// or pcapng magic.
func isPcapMagic(p []byte) bool {
	if len(p) < 4 {
		return false
	}
	for _, m := range [][]byte{
		{0xd4, 0xc3, 0xb2, 0xa1},
		{0xa1, 0xb2, 0xc3, 0xd4},
		{0x4d, 0x3c, 0xb2, 0xa1},
		{0xa1, 0xb2, 0x3c, 0x4d},
		{0x0a, 0x0d, 0x0d, 0x0a},
	} {
		if bytes.Equal(p[:4], m) {
			return true
		}
	}
	return false
}

type classicSource struct {
	r    *pcapgo.Reader
	link layers.LinkType
}

func (s *classicSource) next() (pcapPacket, error) {
	data, ci, err := s.r.ReadPacketData()
	if err != nil {
		return pcapPacket{}, err //nolint:wrapcheck // io.EOF must pass through unchanged
	}
	return pcapPacket{data: data, ci: ci, link: s.link}, nil
}

type ngSource struct {
	r *pcapgo.NgReader
}

func (s *ngSource) next() (pcapPacket, error) {
	data, ci, err := s.r.ReadPacketData()
	if err != nil {
		return pcapPacket{}, err //nolint:wrapcheck // io.EOF must pass through unchanged
	}
	lt := s.r.LinkType()
	if len(ci.AncillaryData) > 0 {
		if v, ok := ci.AncillaryData[0].(layers.LinkType); ok {
			lt = v
		}
	}
	return pcapPacket{data: data, ci: ci, link: lt}, nil
}

// openPcap sniffs the magic and returns a packet source. It never seeks.
func openPcap(br *bufio.Reader) (pcapSource, error) {
	p, err := br.Peek(4)
	if err != nil {
		return nil, fmt.Errorf("record: not a pcap or pcapng capture: %w", err)
	}
	if p[0] == 0x1f && p[1] == 0x8b {
		return nil, errCompressedCapture
	}
	if bytes.Equal(p, []byte{0x0a, 0x0d, 0x0d, 0x0a}) {
		r, err := pcapgo.NewNgReader(br, pcapgo.NgReaderOptions{WantMixedLinkType: true, SkipUnknownVersion: true})
		if err != nil {
			return nil, fmt.Errorf("record: not a pcap or pcapng capture: %w", err)
		}
		return &ngSource{r: r}, nil
	}
	r, err := pcapgo.NewReader(br)
	if err != nil {
		return nil, fmt.Errorf("record: not a pcap or pcapng capture: %w", err)
	}
	return &classicSource{r: r, link: r.LinkType()}, nil
}

// tcpSegment is a decoded TCP segment. tcp points at decoder-owned storage valid until the
// next decode call.
type tcpSegment struct {
	netFlow          gopacket.Flow
	tcp              *layers.TCP
	srcPort, dstPort uint16
	fragment         bool
}

type pcapDecoder struct {
	eth     layers.Ethernet
	dot1q   layers.Dot1Q
	sll     layers.LinuxSLL
	sll2    layers.LinuxSLL2
	lo      layers.Loopback
	ip4     layers.IPv4
	ip6     layers.IPv6
	tcp     layers.TCP
	parsers map[gopacket.LayerType]*gopacket.DecodingLayerParser
	decoded []gopacket.LayerType
}

func newPcapDecoder() *pcapDecoder {
	return &pcapDecoder{parsers: map[gopacket.LayerType]*gopacket.DecodingLayerParser{}}
}

func (d *pcapDecoder) parserFor(first gopacket.LayerType) *gopacket.DecodingLayerParser {
	if p, ok := d.parsers[first]; ok {
		return p
	}
	p := gopacket.NewDecodingLayerParser(first, &d.eth, &d.dot1q, &d.sll, &d.sll2, &d.lo, &d.ip4, &d.ip6, &d.tcp)
	p.IgnoreUnsupported = true
	d.parsers[first] = p
	return p
}

// firstLayer maps a link type (and, for raw IP, the packet) to the first layer to decode.
func firstLayer(lt layers.LinkType, data []byte) (gopacket.LayerType, bool) {
	switch lt {
	case layers.LinkTypeEthernet:
		return layers.LayerTypeEthernet, true
	case layers.LinkTypeLinuxSLL:
		return layers.LayerTypeLinuxSLL, true
	case layers.LinkTypeLinuxSLL2:
		return layers.LayerTypeLinuxSLL2, true
	case layers.LinkTypeNull, layers.LinkTypeLoop:
		return layers.LayerTypeLoopback, true
	case layers.LinkTypeRaw, layers.LinkTypeIPv4, layers.LinkTypeIPv6:
		if len(data) == 0 {
			return 0, true
		}
		switch data[0] >> 4 {
		case 4:
			return layers.LayerTypeIPv4, true
		case 6:
			return layers.LayerTypeIPv6, true
		}
		return 0, true
	default:
		return 0, false
	}
}

// decode extracts the TCP segment of p. ok=false with an empty reason means a silently ignored
// packet (non-IP, non-TCP, undecodable); a non-empty reason is reported once per cause.
func (d *pcapDecoder) decode(p pcapPacket) (seg tcpSegment, ok bool, reason string) {
	first, known := firstLayer(p.link, p.data)
	if !known {
		return tcpSegment{}, false, fmt.Sprintf("unsupported link type %d", int(p.link))
	}
	if first == 0 {
		return tcpSegment{}, false, ""
	}
	d.decoded = d.decoded[:0]
	_ = d.parserFor(first).DecodeLayers(p.data, &d.decoded) //nolint:errcheck // partial decodes are inspected via d.decoded
	var haveIP, haveTCP bool
	for _, lt := range d.decoded {
		switch lt {
		case layers.LayerTypeIPv4:
			seg.netFlow = d.ip4.NetworkFlow()
			seg.fragment = d.ip4.Flags&layers.IPv4MoreFragments != 0 || d.ip4.FragOffset != 0
			haveIP = true
		case layers.LayerTypeIPv6:
			seg.netFlow = d.ip6.NetworkFlow()
			haveIP = true
		case layers.LayerTypeTCP:
			haveTCP = true
		}
	}
	if !haveIP {
		return tcpSegment{}, false, ""
	}
	if seg.fragment {
		return seg, true, ""
	}
	if !haveTCP {
		return tcpSegment{}, false, ""
	}
	seg.tcp = &d.tcp
	seg.srcPort = uint16(d.tcp.SrcPort)
	seg.dstPort = uint16(d.tcp.DstPort)
	return seg, true, ""
}
