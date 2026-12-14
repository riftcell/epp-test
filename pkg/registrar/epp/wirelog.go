package epp

import (
	"fmt"
	"io"
	"log"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

// WithWireLog records every post-login request/response pair the adapter exchanges as redacted Phase 16 recording
// YAML on w (D-04). Redaction happens before any byte reaches w (redact-on-write); login, logout and hello frames are
// never recorded. Off by default. A write error disables the tap and never fails an EPP operation.
// Call FinishWireLog after the session to make sure an empty session still yields a valid file.
func WithWireLog(w io.Writer, level record.Level) Option {
	return func(a *GenericEPPAdapter) {
		rw, err := record.NewWriter(w, record.Options{
			Level:  level,
			Source: record.SourceAdapterTap,
			Tool:   "pkg/registrar/epp",
			Warn:   func(s string) { log.Printf("epp adapter: %s", s) },
		})
		if err != nil {
			a.optErr = fmt.Errorf("wire log: %w", err)
			return
		}
		a.wire = rw
	}
}

// tapWire hands one exchange to the wire log. Caller holds a.mu (withConn). A Writer error disables the tap.
func (a *GenericEPPAdapter) tapWire(req, resp []byte) {
	if a.wire == nil {
		return
	}
	if err := a.wire.Record(req, resp); err != nil {
		a.wire = nil // Writer already warned once
	}
}

// FinishWireLog completes the wire-log document (header-only when nothing was recorded). It does not close w.
func (a *GenericEPPAdapter) FinishWireLog() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.wire == nil {
		return nil
	}
	if err := a.wire.Finish(); err != nil {
		return fmt.Errorf("wire log: finish: %w", err)
	}
	return nil
}
