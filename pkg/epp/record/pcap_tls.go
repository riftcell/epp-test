package record

import "encoding/binary"

// maxTLSRecord is the largest legal TLS record payload (16384 plus 2048 of expansion).
const maxTLSRecord = 16384 + 2048

// looksLikeTLS reports whether first looks like the start of a TLS record stream.
//
// A plaintext EPP stream starts with a 4-byte big-endian total length. A first byte of
// 0x15..0x17 would mean a length of at least 352 MB, above every frame cap, so a valid
// EPP frame can never match (D-11).
func looksLikeTLS(first []byte) bool {
	if len(first) < 5 {
		return false
	}
	switch first[0] {
	case 0x15, 0x16, 0x17:
	default:
		return false
	}
	if first[1] != 0x03 || first[2] > 0x04 {
		return false
	}
	n := int(binary.BigEndian.Uint16(first[3:5]))
	if n < 1 || n > maxTLSRecord {
		return false
	}
	if first[0] == 0x16 && len(first) >= 6 {
		switch first[5] {
		case 0x01, 0x02, 0x04, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10, 0x14:
		default:
			return false
		}
	}
	return true
}
