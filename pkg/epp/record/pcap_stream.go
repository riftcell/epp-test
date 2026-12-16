package record

import (
	"encoding/binary"
	"fmt"
	"time"
)

// minFrameTotal is the smallest plausible frame: 4 header bytes plus "<a/>"-sized body.
const minFrameTotal = 4 + 5

type tsMark struct {
	end int64
	ts  time.Time
}

// frameScanner extracts RFC 5734 frames from a reassembled byte stream. It buffers at most
// maxFrame+4 bytes, resynchronises after damage and reports one diagnostic per bad region.
type frameScanner struct {
	buf      []byte
	start    int
	off      int64 // stream offset of buf[0]
	maxFrame int
	maxDocs  int
	docs     int
	marks    []tsMark
	inBad    bool
	limitHit bool
}

func newFrameScanner(maxFrame int, maxDocs int) *frameScanner {
	return &frameScanner{maxFrame: maxFrame, maxDocs: maxDocs}
}

// Buffered returns the number of bytes currently held.
func (s *frameScanner) Buffered() int { return len(s.buf) - s.start }

// Feed appends data captured at ts. gap=true means bytes were lost immediately before data.
func (s *frameScanner) Feed(data []byte, ts time.Time, gap bool) ([]Document, []Diagnostic) {
	if s.limitHit {
		return nil, nil
	}
	var docs []Document
	var diags []Diagnostic
	if gap {
		if n := s.Buffered(); n > 0 {
			diags = append(diags, Diagnostic{Offset: s.off + int64(s.start), Msg: fmt.Sprintf("gap in stream: %d bytes lost or damaged before this point; resynchronising", n)})
			s.off += int64(len(s.buf))
			s.buf = s.buf[:0]
			s.start = 0
		} else {
			diags = append(diags, Diagnostic{Offset: s.off + int64(s.start), Msg: "gap in stream: bytes missing before this point; resynchronising"})
		}
		s.inBad = true
	}
	s.buf = append(s.buf, data...)
	s.marks = append(s.marks, tsMark{end: s.off + int64(len(s.buf)), ts: ts})

	skip := func(msg string) {
		if !s.inBad {
			diags = append(diags, Diagnostic{Offset: s.off + int64(s.start), Msg: msg})
			s.inBad = true
		}
		s.start++
	}
	for {
		avail := s.Buffered()
		if avail < 4 {
			break
		}
		total := binary.BigEndian.Uint32(s.buf[s.start:])
		if total < minFrameTotal || uint64(total-4) > uint64(s.maxFrame) {
			skip("damaged or non-EPP data skipped; resynchronising")
			continue
		}
		payload := int(total - 4)
		have := avail - 4
		if have > 32 {
			have = 32
		}
		ok, decided := xmlStart(s.buf[s.start+4 : s.start+4+have])
		if decided && !ok {
			skip("damaged or non-EPP data skipped; resynchronising")
			continue
		}
		if !decided || avail < 4+payload {
			break
		}
		body := append([]byte(nil), s.buf[s.start+4:s.start+4+payload]...)
		if Direction(body) == DirUnknown {
			skip("frame is not an EPP document; resynchronising")
			continue
		}
		frameStart := s.off + int64(s.start)
		s.docs++
		if s.docs > s.maxDocs {
			s.limitHit = true
			diags = append(diags, Diagnostic{Offset: frameStart, Msg: "document limit reached; remaining frames ignored"})
			s.buf, s.start, s.marks = nil, 0, nil
			return docs, diags
		}
		docs = append(docs, Document{Body: body, Offset: frameStart + 4, Time: s.timeAt(frameStart)})
		s.inBad = false
		s.start += 4 + payload
	}
	s.compact()
	return docs, diags
}

// timeAt returns the timestamp of the chunk holding the stream offset pos.
func (s *frameScanner) timeAt(pos int64) time.Time {
	for _, m := range s.marks {
		if m.end > pos {
			return m.ts
		}
	}
	return time.Time{}
}

func (s *frameScanner) compact() {
	consumed := s.off + int64(s.start)
	i := 0
	for i < len(s.marks) && s.marks[i].end <= consumed {
		i++
	}
	// keep the mark of the chunk that still holds unconsumed bytes
	s.marks = append(s.marks[:0], s.marks[i:]...)
	if s.start > len(s.buf)/2 || s.start > 64<<10 {
		n := copy(s.buf, s.buf[s.start:])
		s.buf = s.buf[:n]
		s.off += int64(s.start)
		s.start = 0
	}
}

// Finish reports a trailing incomplete frame.
func (s *frameScanner) Finish() []Diagnostic {
	if s.limitHit || s.inBad || s.Buffered() == 0 {
		return nil
	}
	return []Diagnostic{{Offset: s.off + int64(s.start), Msg: fmt.Sprintf("incomplete frame at end of stream (%d bytes)", s.Buffered())}}
}

// xmlStart decides whether b begins an XML document: optional BOM and whitespace, then "<?xml"
// or "<" plus a name-start byte. decided=false means more bytes are needed.
func xmlStart(b []byte) (ok, decided bool) {
	const bom = "\xef\xbb\xbf"
	i := 0
	for j := 0; j < len(bom) && j < len(b); j++ {
		if b[j] != bom[j] {
			break
		}
		if j == len(bom)-1 {
			i = len(bom)
		}
	}
	if i == 0 && len(b) > 0 && len(b) < len(bom) && string(b) == bom[:len(b)] {
		return false, false
	}
	for i < len(b) && i < 16 && (b[i] == ' ' || b[i] == '\t' || b[i] == '\r' || b[i] == '\n') {
		i++
	}
	if i >= 16 {
		return false, true
	}
	if i >= len(b) {
		return false, false
	}
	if b[i] != '<' {
		return false, true
	}
	if i+1 >= len(b) {
		return false, false
	}
	c := b[i+1]
	if c == '?' {
		const decl = "<?xml"
		rest := b[i:]
		n := len(decl)
		if len(rest) < n {
			if string(rest) == decl[:len(rest)] {
				return false, false
			}
			return false, true
		}
		return string(rest[:n]) == decl, true
	}
	if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		return true, true
	}
	return false, true
}
