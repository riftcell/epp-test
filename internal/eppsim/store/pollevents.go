package store

import (
	"fmt"
	"strings"
	"time"
)

// PollEvents is a bitmask of server-initiated poll message classes (Phase 21 D-13). Zero = none.
type PollEvents uint16

// Poll message classes.
const (
	PollPurge PollEvents = 1 << iota
	PollExpiry
	PollAutoRenew
	PollRestore
	PollStatus
	PollRegistryLock
	PollRegistryUnlock
	PollSuspend
	PollReinstate
	PollContactCleanup

	PollAll = PollPurge | PollExpiry | PollAutoRenew | PollRestore | PollStatus |
		PollRegistryLock | PollRegistryUnlock | PollSuspend | PollReinstate | PollContactCleanup
)

// Has reports whether every bit of c is set (and c is non-zero).
func (p PollEvents) Has(c PollEvents) bool { return c != 0 && p&c == c }

// ParsePollEvents parses a comma list of purge, expiry, autorenew, restore, status, registry_lock, registry_unlock, suspend, reinstate, contact_cleanup or all. "" = 0.
func ParsePollEvents(s string) (PollEvents, error) {
	var out PollEvents
	if strings.TrimSpace(s) == "" {
		return 0, nil
	}
	for _, w := range strings.Split(s, ",") {
		w = strings.ToLower(strings.TrimSpace(w))
		switch w {
		case "purge":
			out |= PollPurge
		case "expiry":
			out |= PollExpiry
		case "autorenew":
			out |= PollAutoRenew
		case "restore":
			out |= PollRestore
		case "status":
			out |= PollStatus
		case "registry_lock":
			out |= PollRegistryLock
		case "registry_unlock":
			out |= PollRegistryUnlock
		case "suspend":
			out |= PollSuspend
		case "reinstate":
			out |= PollReinstate
		case "contact_cleanup":
			out |= PollContactCleanup
		case "all":
			out |= PollAll
		default:
			return 0, fmt.Errorf("unknown poll event class %q (want purge, expiry, autorenew, restore, status, registry_lock, registry_unlock, suspend, reinstate, contact_cleanup or all)", w)
		}
	}
	return out, nil
}

// PanView is the payload of a domain:panData poll message (RFC 5731 §3.3): a pending action result.
type PanView struct {
	Name   string
	Result bool
	Date   time.Time
	// ClTRID and SvTRID are the paTRID children; empty ClTRID is omitted and empty SvTRID falls back to MOCK-EVT-<msgID>.
	ClTRID string
	SvTRID string
}

// pollTo enqueues a server-initiated message of the given class to clID, stamped with the event time at. It does
// nothing when the class is disabled; a full queue drops the message and never affects registry state (D-16).
// Caller holds r.mu (write).
func (r *Registry) pollTo(class PollEvents, ev PollEventData, clID, text string, pan *PanView, at time.Time) {
	if !r.pollEvents.Has(class) || clID == "" {
		return
	}
	r.enqueueEvent(clID, Message{Text: text, Pan: pan, QDate: at}, ev, at)
}

// pollPurge reports the purge of d at event time at to its (previous) sponsor.
func (r *Registry) pollPurge(d *Domain, at time.Time) {
	text := "Domain " + d.Name + " purged."
	if r.hasPollTemplate("purge") {
		text = r.pollText("purge", text, map[string]string{"name": d.Name, "date": ymd(at), "registrar": d.ClID})
	}
	r.pollTo(PollPurge, PollEventData{Class: "purge", Domain: d.Name}, d.ClID, text, &PanView{Name: d.Name, Result: true, Date: at}, at)
}

// pollAlways enqueues a server-initiated message to clID regardless of the --poll-events classes (the quarantine
// purge message, EURid). A full queue drops it. Caller holds r.mu (write).
func (r *Registry) pollAlways(ev PollEventData, clID, text string, at time.Time) {
	if clID == "" {
		return
	}
	r.enqueueEvent(clID, Message{Text: text, QDate: at}, ev, at)
}
