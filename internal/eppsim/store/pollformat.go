package store

import (
	"fmt"
	"strings"
	"time"
)

// PollEventData describes one server-initiated message so a profile can render its own payload.
type PollEventData struct {
	Class              string // template class key, e.g. "verification_hold"
	Domain             string // domain name, or contact id for contact classes
	ClID               string // recipient registrar
	At                 time.Time
	Transfer           *TransferView // domain_transfer / contact_transfer classes
	Statuses           []string      // registry lock classes
	Deactivate, Delete time.Time     // verification classes
	Text               string        // rendered generic wording
}

// PollPayload is a profile-rendered payload. ReplaceResData true means RFC trnData/panData are dropped.
type PollPayload struct {
	ResData, Ext   string
	ReplaceResData bool
}

// applyPayload merges a profile payload into m.
func applyPayload(m *Message, p PollPayload) {
	m.Ext = p.Ext
	if p.ReplaceResData {
		m.Transfer = nil
		m.Pan = nil
		m.ResData = p.ResData
		return
	}
	if p.ResData != "" && m.Transfer == nil && m.Pan == nil {
		m.ResData = p.ResData
	}
}

// PollFormat selects how server-initiated poll messages are rendered.
type PollFormat int

const (
	// PollFormatGeneric keeps the registry-neutral payloads.
	PollFormatGeneric PollFormat = iota
	// PollFormatProfile lets the active profile render its own payloads.
	PollFormatProfile
)

// ParsePollFormat parses "", "generic" or "profile".
func ParsePollFormat(s string) (PollFormat, error) {
	switch s {
	case "", "generic":
		return PollFormatGeneric, nil
	case "profile":
		return PollFormatProfile, nil
	}
	return PollFormatGeneric, fmt.Errorf("invalid poll format %q (want generic or profile)", s)
}

func (f PollFormat) String() string {
	if f == PollFormatProfile {
		return "profile"
	}
	return "generic"
}

// enqueueEvent queues m for clID at time at, applying the case payload (verification classes) and, when the poll
// format is profile, the profile formatter. Caller holds r.mu.
func (r *Registry) enqueueEvent(clID string, m Message, ev PollEventData, at time.Time) {
	ev.ClID, ev.At, ev.Text = clID, at, m.Text
	if ev.Transfer == nil {
		ev.Transfer = m.Transfer
	}
	if r.casePayload != nil && strings.HasPrefix(ev.Class, "verification_") {
		if p, ok := r.casePayload(ev); ok {
			applyPayload(&m, p)
		}
	}
	if r.pollFormat == PollFormatProfile && r.pollFormatter != nil {
		if p, ok := r.pollFormatter(ev); ok {
			applyPayload(&m, p)
		}
	}
	r.enqueueLocked(clID, m, at)
}
