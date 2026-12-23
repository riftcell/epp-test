package frame

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const eppHeaderLen = 4

// ErrFrameTooLarge is returned (wrapped) when a frame header announces a
// payload larger than the configured limit.
var ErrFrameTooLarge = errors.New("epp: frame exceeds maximum size")

// DefaultMaxFrame is the default maximum payload size (1 MiB) for servers
// reading frames from untrusted clients.
const DefaultMaxFrame = 1 << 20

// ReadFrame reads one EPP frame from r without any size limit.
//
// EPP RFC 5734: the 4-byte big-endian header encodes the TOTAL frame length,
// including the 4 header bytes themselves. Body length = totalLen - 4.
// A totalLen < 4 is invalid (the header cannot reference fewer bytes than itself).
//
// Use ReadFrameLimit for input from untrusted peers.
func ReadFrame(r io.Reader) ([]byte, error) {
	return readFrame(r, math.MaxUint32)
}

// ReadFrameLimit is like ReadFrame but rejects, before allocating, any frame
// whose payload (header excluded) exceeds maxPayload bytes. The returned error
// wraps ErrFrameTooLarge in that case. maxPayload must be positive.
func ReadFrameLimit(r io.Reader, maxPayload int) ([]byte, error) {
	if maxPayload <= 0 {
		return nil, fmt.Errorf("epp: invalid frame limit %d (must be > 0)", maxPayload)
	}
	return readFrame(r, uint64(maxPayload))
}

func readFrame(r io.Reader, maxPayload uint64) ([]byte, error) {
	var hdr [eppHeaderLen]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, fmt.Errorf("epp: read frame header: %w", err)
	}
	total := binary.BigEndian.Uint32(hdr[:])
	if total < eppHeaderLen {
		return nil, fmt.Errorf("epp: invalid frame length %d (must be >= %d)", total, eppHeaderLen)
	}
	if uint64(total-eppHeaderLen) > maxPayload {
		return nil, fmt.Errorf("%w: payload %d bytes (max %d)", ErrFrameTooLarge, total-eppHeaderLen, maxPayload)
	}
	body := make([]byte, total-eppHeaderLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, fmt.Errorf("epp: read frame body: %w", err)
	}
	return body, nil
}

// WriteFrame writes data as one EPP frame to w.
//
// EPP RFC 5734: the 4-byte big-endian header value equals len(data) + 4
// (total = header + payload). This off-by-four is mandated by the RFC.
func WriteFrame(w io.Writer, data []byte) error {
	total := uint32(len(data) + eppHeaderLen)
	var hdr [eppHeaderLen]byte
	binary.BigEndian.PutUint32(hdr[:], total)
	if _, err := w.Write(hdr[:]); err != nil {
		return fmt.Errorf("epp: write frame header: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("epp: write frame body: %w", err)
	}
	return nil
}

// Encode returns data prefixed with its EPP frame header, the same bytes WriteFrame emits.
func Encode(data []byte) []byte {
	out := make([]byte, eppHeaderLen, eppHeaderLen+len(data))
	binary.BigEndian.PutUint32(out, uint32(len(data)+eppHeaderLen))
	return append(out, data...)
}
