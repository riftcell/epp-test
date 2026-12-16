package record

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/reassembly"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

// ErrTLSCapture is returned when a capture holds only TLS-encrypted flows.
var ErrTLSCapture = errors.New("record: the capture is TLS-encrypted and pcap import needs plaintext EPP; record the session with mock-epp-server proxy mode and --record instead, or capture behind a TLS-terminating proxy")

// Flow statuses reported in PcapFlow.Status.
const (
	flowImported  = "imported"
	flowTLS       = "TLS (skipped)"
	flowNotEPP    = "not EPP (skipped)"
	flowNoExchang = "no complete exchanges"
)

// PcapFlow summarises one TCP flow of a capture.
type PcapFlow struct {
	Endpoints string
	Exchanges int
	Status    string // "imported", "TLS (skipped)", "not EPP (skipped)", "no complete exchanges"
	Gaps      int
}

// PcapReport describes what a pcap import found.
type PcapReport struct {
	Flows            []PcapFlow
	Packets          int
	TruncatedPackets int
	SnaplenHint      bool
}

// pcapLimits bounds every resource a hostile capture could exhaust. Zero fields take defaults.
type pcapLimits struct {
	MaxInput     int64
	MaxPackets   int
	MaxFlows     int
	MaxFrame     int
	MaxDocs      int
	PagesPerConn int
	PagesTotal   int
	MaxDiags     int
}

func defaultPcapLimits() pcapLimits {
	return pcapLimits{
		MaxInput:     defaultMaxInput,
		MaxPackets:   5_000_000,
		MaxFlows:     4096,
		MaxFrame:     frame.DefaultMaxFrame,
		MaxDocs:      100_000,
		PagesPerConn: 64,
		PagesTotal:   4096,
		MaxDiags:     1000,
	}
}

func (o ImportOptions) pcapLimits() pcapLimits {
	l := defaultPcapLimits()
	if o.MaxInput > 0 {
		l.MaxInput = o.MaxInput
	}
	if o.limits == nil {
		return l
	}
	u := o.limits
	if u.MaxInput > 0 {
		l.MaxInput = u.MaxInput
	}
	if u.MaxPackets > 0 {
		l.MaxPackets = u.MaxPackets
	}
	if u.MaxFlows > 0 {
		l.MaxFlows = u.MaxFlows
	}
	if u.MaxFrame > 0 {
		l.MaxFrame = u.MaxFrame
	}
	if u.MaxDocs > 0 {
		l.MaxDocs = u.MaxDocs
	}
	if u.PagesPerConn > 0 {
		l.PagesPerConn = u.PagesPerConn
	}
	if u.PagesTotal > 0 {
		l.PagesTotal = u.PagesTotal
	}
	if u.MaxDiags > 0 {
		l.MaxDiags = u.MaxDiags
	}
	return l
}

type pcapCtx struct{ ci gopacket.CaptureInfo }

func (c pcapCtx) GetCaptureInfo() gopacket.CaptureInfo { return c.ci }

type pcapFlowState struct {
	id        int
	endpoints string
	scanners  [2]*frameScanner
	decided   [2]bool
	tls       bool
	hadData   bool
	gaps      int
	docs      []Document
}

type pcapImporter struct {
	lim       pcapLimits
	flows     []*pcapFlowState
	ignored   int
	totalDocs int
	docLimit  bool
	diags     []Diagnostic
	suppress  int
}

func (p *pcapImporter) addDiag(d Diagnostic) {
	if len(p.diags) >= p.lim.MaxDiags {
		p.suppress++
		return
	}
	p.diags = append(p.diags, d)
}

func (p *pcapImporter) flowDiag(f *pcapFlowState, d Diagnostic) {
	d.Msg = fmt.Sprintf("flow %d (%s): %s", f.id, f.endpoints, d.Msg)
	p.addDiag(d)
}

// New implements reassembly.StreamFactory.
func (p *pcapImporter) New(netFlow, tcpFlow gopacket.Flow, _ *layers.TCP, _ reassembly.AssemblerContext) reassembly.Stream {
	if len(p.flows) >= p.lim.MaxFlows {
		p.ignored++
		return limitedStream{}
	}
	f := &pcapFlowState{
		id: len(p.flows) + 1,
		endpoints: net.JoinHostPort(netFlow.Src().String(), tcpFlow.Src().String()) + " -> " +
			net.JoinHostPort(netFlow.Dst().String(), tcpFlow.Dst().String()),
	}
	f.scanners[0] = newFrameScanner(p.lim.MaxFrame, p.lim.MaxDocs)
	f.scanners[1] = newFrameScanner(p.lim.MaxFrame, p.lim.MaxDocs)
	p.flows = append(p.flows, f)
	return &pcapStream{imp: p, flow: f}
}

type limitedStream struct{}

func (limitedStream) Accept(*layers.TCP, gopacket.CaptureInfo, reassembly.TCPFlowDirection, reassembly.Sequence, *bool, reassembly.AssemblerContext) bool {
	return false
}
func (limitedStream) ReassembledSG(reassembly.ScatterGather, reassembly.AssemblerContext) {}
func (limitedStream) ReassemblyComplete(reassembly.AssemblerContext) bool                 { return true }

type pcapStream struct {
	imp  *pcapImporter
	flow *pcapFlowState
}

func (s *pcapStream) Accept(_ *layers.TCP, _ gopacket.CaptureInfo, _ reassembly.TCPFlowDirection, _ reassembly.Sequence, start *bool, _ reassembly.AssemblerContext) bool {
	*start = true // accept mid-session captures; checksums are never verified
	return true
}

func (s *pcapStream) ReassembledSG(sg reassembly.ScatterGather, _ reassembly.AssemblerContext) {
	n, _ := sg.Lengths()
	dir, _, _, skip := sg.Info()
	f := s.flow
	di := 0
	if dir == reassembly.TCPDirServerToClient {
		di = 1
	}
	gap := skip > 0
	if gap {
		f.gaps++
	}
	if n == 0 || f.tls {
		return
	}
	f.hadData = true
	data := append([]byte(nil), sg.Fetch(n)...)
	if !f.decided[di] {
		f.decided[di] = true
		if looksLikeTLS(data) {
			f.tls = true
			f.docs = nil
			return
		}
	}
	docs, diags := f.scanners[di].Feed(data, sg.CaptureInfo(0).Timestamp, gap)
	for _, d := range diags {
		s.imp.flowDiag(f, d)
	}
	if room := s.imp.lim.MaxDocs - s.imp.totalDocs; len(docs) > room {
		docs = docs[:room]
		if !s.imp.docLimit {
			s.imp.docLimit = true
			s.imp.addDiag(Diagnostic{Msg: fmt.Sprintf("document limit reached (%d documents); rest ignored", s.imp.lim.MaxDocs)})
		}
	}
	s.imp.totalDocs += len(docs)
	f.docs = append(f.docs, docs...)
}

func (s *pcapStream) ReassemblyComplete(reassembly.AssemblerContext) bool { return true }

func portWanted(ports []uint16, seg tcpSegment) bool {
	if len(ports) == 0 {
		return true
	}
	for _, p := range ports {
		if seg.srcPort == p || seg.dstPort == p {
			return true
		}
	}
	return false
}

// importPcap reads a plaintext pcap or pcapng capture, reassembles each TCP flow, pairs every
// flow alone and writes the merged exchanges in capture-time order.
func importPcap(br *bufio.Reader, opts ImportOptions, w *Writer) ([]Diagnostic, error) {
	imp := &pcapImporter{lim: opts.pcapLimits()}
	lim := imp.lim
	cr := &countingReader{r: io.LimitReader(br, lim.MaxInput+1)}
	src, err := openPcap(bufio.NewReaderSize(cr, 64<<10))
	if err != nil {
		return nil, err
	}
	asm := reassembly.NewAssembler(reassembly.NewStreamPool(imp))
	asm.MaxBufferedPagesTotal = lim.PagesTotal
	asm.MaxBufferedPagesPerConnection = lim.PagesPerConn

	var (
		dec         = newPcapDecoder()
		report      PcapReport
		fragments   int
		seenReasons = map[string]bool{}
	)
	for {
		pkt, err := src.next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				if cr.n > lim.MaxInput {
					imp.addDiag(Diagnostic{Offset: lim.MaxInput, Msg: fmt.Sprintf("input truncated at %d bytes", lim.MaxInput)})
				} else {
					imp.addDiag(Diagnostic{Offset: cr.n, Msg: "capture read error: " + err.Error()})
				}
			} else if cr.n > lim.MaxInput {
				imp.addDiag(Diagnostic{Offset: lim.MaxInput, Msg: fmt.Sprintf("input truncated at %d bytes", lim.MaxInput)})
			}
			break
		}
		if report.Packets >= lim.MaxPackets {
			imp.addDiag(Diagnostic{Msg: fmt.Sprintf("packet limit reached (%d packets); rest ignored", lim.MaxPackets)})
			break
		}
		report.Packets++
		if pkt.ci.CaptureLength < pkt.ci.Length {
			report.TruncatedPackets++
			report.SnaplenHint = true
		}
		seg, ok, reason := dec.decode(pkt)
		if !ok {
			if reason != "" && !seenReasons[reason] {
				seenReasons[reason] = true
				imp.addDiag(Diagnostic{Msg: reason})
			}
			continue
		}
		if seg.fragment {
			fragments++
			continue
		}
		if !portWanted(opts.Ports, seg) {
			continue
		}
		asm.AssembleWithContext(seg.netFlow, seg.tcp, pcapCtx{ci: pkt.ci})
	}
	asm.FlushAll()
	if fragments > 0 {
		imp.addDiag(Diagnostic{Msg: fmt.Sprintf("IP fragments skipped (not reassembled): %d packets", fragments)})
	}
	if imp.ignored > 0 {
		imp.addDiag(Diagnostic{Msg: fmt.Sprintf("flow limit exceeded (%d flows ignored)", imp.ignored)})
	}

	var (
		all      []pairItem
		eppFlows int
		tlsFlows int
	)
	for _, f := range imp.flows {
		for _, sc := range f.scanners {
			for _, d := range sc.Finish() {
				imp.flowDiag(f, d)
			}
		}
		pf := PcapFlow{Endpoints: f.endpoints, Gaps: f.gaps}
		switch {
		case f.tls && len(f.docs) == 0:
			pf.Status = flowTLS
			tlsFlows++
		case len(f.docs) == 0:
			pf.Status = flowNotEPP
		default:
			eppFlows++
			docs := f.docs
			rank := func(d Document) int {
				if Direction(d.Body) == DirClient {
					return 0
				}
				return 1
			}
			sort.SliceStable(docs, func(i, j int) bool {
				if !docs[i].Time.Equal(docs[j].Time) {
					return docs[i].Time.Before(docs[j].Time)
				}
				return rank(docs[i]) < rank(docs[j])
			})
			items, diags := pairOnly(docs)
			for _, d := range diags {
				imp.flowDiag(f, d)
			}
			for _, it := range items {
				if it.kind == pairExchange {
					pf.Exchanges++
				}
			}
			all = append(all, items...)
			pf.Status = flowImported
			if pf.Exchanges == 0 {
				pf.Status = flowNoExchang
			}
		}
		report.Flows = append(report.Flows, pf)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].when().Before(all[j].when()) })
	applyPairs(all, w)

	if imp.suppress > 0 {
		imp.diags = append(imp.diags, Diagnostic{Msg: fmt.Sprintf("%d further diagnostics suppressed", imp.suppress)})
	}
	if opts.Report != nil {
		*opts.Report = report
	}
	if eppFlows == 0 && tlsFlows > 0 {
		return imp.diags, ErrTLSCapture
	}
	return imp.diags, nil
}
