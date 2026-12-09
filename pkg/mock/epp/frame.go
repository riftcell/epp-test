package epp

import (
	"io"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

// DefaultMaxFrame is the default maximum payload size for untrusted input.
const DefaultMaxFrame = frame.DefaultMaxFrame

// ErrFrameTooLarge is returned (wrapped) when a frame exceeds the limit.
var ErrFrameTooLarge = frame.ErrFrameTooLarge

// ReadFrameLimit reads one EPP frame, rejecting payloads above maxPayload bytes.
func ReadFrameLimit(r io.Reader, maxPayload int) ([]byte, error) {
	return frame.ReadFrameLimit(r, maxPayload) //nolint:wrapcheck // thin wrapper — caller context is at the mock server level
}

// ReadFrame reads one EPP frame. See pkg/epp/frame for the RFC 5734 framing rule.
func ReadFrame(r io.Reader) ([]byte, error) { return frame.ReadFrame(r) } //nolint:wrapcheck // thin wrapper — caller context is at the mock server level

// WriteFrame writes data as one EPP frame. See pkg/epp/frame for the RFC 5734 framing rule.
func WriteFrame(w io.Writer, data []byte) error { return frame.WriteFrame(w, data) } //nolint:wrapcheck // thin wrapper — caller context is at the mock server level
