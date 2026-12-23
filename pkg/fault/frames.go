package fault

import "encoding/binary"

// Framing selects the wire framing used when building malformed frames.
type Framing int

const (
	// FramingEPP is the RFC 5734 header: uint32 big-endian counting header plus body.
	FramingEPP Framing = iota
	// FramingRRI is the DENIC RRI header: uint32 big-endian counting the payload only.
	FramingRRI
)

// WithFraming sets the framing used by ApplyResponseFault (default FramingEPP).
func WithFraming(f Framing) EngineOption {
	return func(e *FaultEngine) { e.framing = f }
}

// BuildMalformed returns the exact bytes written for a malformed-frame kind, where body is
// the valid response payload of length n. ok is false for kinds it does not build.
//
// Bytes (EPP framing / RRI framing; hdr is a big-endian uint32):
//
//	length_overflow: hdr=n+4+100 / hdr=n+100, then body
//	length_huge:     FF FF FF FF (0xFFFFFFFF) only, both framings
//	zero_length:     00 00 00 00 only, both framings
//	short_header:    first 2 bytes of the valid header (EPP n+4, RRI n) only
//	truncate_close:  valid header (EPP n+4, RRI n), then body[:n/2]
//
// After the bytes are written the caller closes the connection.
func BuildMalformed(kind string, f Framing, body []byte) (wire []byte, ok bool) {
	n := len(body)
	valid := uint32(n)
	if f == FramingEPP {
		valid = uint32(n + 4)
	}
	hdr := func(v uint32) []byte {
		var h [4]byte
		binary.BigEndian.PutUint32(h[:], v)
		return h[:]
	}
	switch kind {
	case "length_overflow":
		return append(hdr(valid+100), body...), true
	case "length_huge":
		return []byte{0xFF, 0xFF, 0xFF, 0xFF}, true
	case "zero_length":
		return []byte{0, 0, 0, 0}, true
	case "short_header":
		return hdr(valid)[:2], true
	case "truncate_close":
		return append(hdr(valid), body[:n/2]...), true
	}
	return nil, false
}
