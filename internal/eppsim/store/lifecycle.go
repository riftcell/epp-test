package store

import (
	"container/heap"
	"fmt"
	"slices"
	"time"
)

// RGP grace kinds reported in rgp:rgpStatus for the create-side and renew-side grace windows (RFC 3915, Phase 21).
const (
	RGPAddPeriod       = "addPeriod"
	RGPRenewPeriod     = "renewPeriod"
	RGPAutoRenewPeriod = "autoRenewPeriod"
	RGPTransferPeriod  = "transferPeriod"
)

// Default grace windows (ICANN values, Phase 21 D-08). Used only when Options.Grace is on and the matching
// duration is <= 0.
const (
	DefaultAddGrace       = 5 * 24 * time.Hour
	DefaultRenewGrace     = 5 * 24 * time.Hour
	DefaultAutoRenewGrace = 45 * 24 * time.Hour
	DefaultTransferGrace  = 5 * 24 * time.Hour
)

// ExDateMode says what happens when a domain's expiry date passes on the virtual clock.
type ExDateMode string

// Expiry-date modes. The zero value "" is treated as ExDateOff.
const (
	ExDateOff       ExDateMode = "off"
	ExDateAutoRenew ExDateMode = "autorenew"
	ExDateExpire    ExDateMode = "expire"
)

// ParseExDateMode parses a mode name; "" and "off" both mean ExDateOff.
func ParseExDateMode(s string) (ExDateMode, error) {
	switch ExDateMode(s) {
	case "", ExDateOff:
		return ExDateOff, nil
	case ExDateAutoRenew:
		return ExDateAutoRenew, nil
	case ExDateExpire:
		return ExDateExpire, nil
	}
	return ExDateOff, fmt.Errorf("unknown exdate mode %q (want off, autorenew or expire)", s)
}

// RestoreMode says how rgp:restore completes (RFC 3915): report is the two-step flow (request, then report);
// request restores the domain on the request itself.
type RestoreMode string

// Restore modes. The zero value "" is treated as RestoreModeReport.
const (
	RestoreModeReport  RestoreMode = "report"
	RestoreModeRequest RestoreMode = "request"
)

// ParseRestoreMode parses a mode name; "" means report.
func ParseRestoreMode(s string) (RestoreMode, error) {
	switch RestoreMode(s) {
	case "", RestoreModeReport:
		return RestoreModeReport, nil
	case RestoreModeRequest:
		return RestoreModeRequest, nil
	}
	return RestoreModeReport, fmt.Errorf("restore mode must be report or request, got %q", s)
}

// GraceWindow is an active RFC 3915 grace window on a domain (Phase 21). One window per kind.
type GraceWindow struct {
	Kind string
	End  time.Time
}

// graceOrder is the fixed rendering/storage order of grace kinds.
var graceOrder = []string{RGPAddPeriod, RGPRenewPeriod, RGPAutoRenewPeriod, RGPTransferPeriod}

func graceRank(kind string) int {
	for i, k := range graceOrder {
		if k == kind {
			return i
		}
	}
	return len(graceOrder)
}

func (r *Registry) graceLen(kind string) time.Duration {
	switch kind {
	case RGPAddPeriod:
		return r.addGrace
	case RGPRenewPeriod:
		return r.renewGrace
	case RGPAutoRenewPeriod:
		return r.autoRenewGrace
	case RGPTransferPeriod:
		return r.transferGrace
	}
	return 0
}

// openGrace opens (or replaces) the grace window of the given kind on nd, ending graceLen after at. No-op when
// grace is off. nd must be a private copy. Caller holds r.mu.
func (r *Registry) openGrace(nd *Domain, kind string, at time.Time) {
	if !r.grace {
		return
	}
	if r.graceLen(kind) == 0 {
		// kind set to none (A7): no window. Never true on the v1.4 path, where durOr always yields a positive length.
		return
	}
	w := GraceWindow{Kind: kind, End: at.Add(r.graceLen(kind))}
	out := make([]GraceWindow, 0, len(nd.Grace)+1)
	for _, e := range nd.Grace {
		if e.Kind != kind {
			out = append(out, e)
		}
	}
	out = append(out, w)
	slices.SortFunc(out, func(a, b GraceWindow) int { return graceRank(a.Kind) - graceRank(b.Kind) })
	nd.Grace = out
}

// addPeriodActive reports whether d has an addPeriod window ending after now.
func addPeriodActive(d *Domain, now time.Time) bool {
	for _, w := range d.Grace {
		if w.Kind == RGPAddPeriod && w.End.After(now) {
			return true
		}
	}
	return false
}

// graceStatuses returns the kinds of d's windows still active at now, in fixed order.
func graceStatuses(d *Domain, now time.Time) []string {
	var out []string
	for _, w := range d.Grace {
		if w.End.After(now) {
			out = append(out, w.Kind)
		}
	}
	return out
}

// pruneGrace drops lapsed windows (replace-only). Caller holds r.mu (write).
func (r *Registry) pruneGrace(now time.Time) {
	if !r.grace {
		return
	}
	for name, d := range r.domains {
		if len(d.Grace) == 0 || !slices.ContainsFunc(d.Grace, func(w GraceWindow) bool { return !w.End.After(now) }) {
			continue
		}
		nd := cloneDomain(d)
		nd.Grace = slices.DeleteFunc(nd.Grace, func(w GraceWindow) bool { return !w.End.After(now) })
		if len(nd.Grace) == 0 {
			nd.Grace = nil
		}
		r.unlinkDomain(d)
		r.domains[name] = nd
		r.linkDomain(nd)
	}
}

// daysText formats d as "N days" when it divides 24h evenly, else via Duration.String.
func daysText(d time.Duration) string {
	if d > 0 && d%(24*time.Hour) == 0 {
		n := int64(d / (24 * time.Hour))
		if n == 1 {
			return "1 day"
		}
		return fmt.Sprintf("%d days", n)
	}
	return d.String()
}

// maxAutoRenewChain bounds chained auto-renewals per domain per expireLocked call (loop guard).
const maxAutoRenewChain = 4 * 250 // 1000 renewals; written as a product so it is not mistaken for a result code

// pushExDateIfDue pushes an exDate event for the named domain when its exDate is due. Duplicates are harmless:
// stale events are dropped at pop. Caller holds r.mu.
func (r *Registry) pushExDateIfDue(h *eventHeap, name string, now time.Time) {
	d, ok := r.domains[name]
	if ok && r.exDateActive() && !d.ExDate.IsZero() && !now.Before(d.ExDate) && d.RGP == nil && d.DeleteAt.IsZero() {
		heap.Push(h, event{d.ExDate, evExDate, name})
	}
}

// handleExDateLocked applies an exDate passage (D-10, D-11): auto-renew for 12 months or server-initiated delete.
// Every effect is stamped with the event time, never the current time. Caller holds r.mu.
func (r *Registry) handleExDateLocked(ev event, h *eventHeap, now time.Time, guard map[string]int) {
	d, ok := r.domains[ev.name]
	if !ok || d.RGP != nil || !d.DeleteAt.IsZero() || !d.ExDate.Equal(ev.at) {
		return
	}
	if r.scheduledDeleteLocks && !d.DelDate.IsZero() {
		// A scheduled delete wins over autorenew and expiry: the scheduled-delete event does the work.
		return
	}
	at := ev.at
	switch r.exMode {
	case ExDateAutoRenew:
		if guard[d.Name] >= maxAutoRenewChain {
			if guard[d.Name] == maxAutoRenewChain {
				guard[d.Name]++
				r.logf("mock-epp-server: warning: auto-renew loop guard hit for %s", d.Name)
			}
			return
		}
		guard[d.Name]++
		nd := cloneDomain(d)
		nd.ExDate = AddMonths(d.ExDate, 12)
		nd.UpDate = at
		if nd.Transfer != nil && nd.Transfer.Status == TrPending {
			nd.Transfer.ExDate = AddMonths(nd.ExDate, nd.Transfer.Months)
		}
		r.openGrace(nd, RGPAutoRenewPeriod, at)
		r.domains[nd.Name] = nd
		text := "Domain " + nd.Name + " auto-renewed until " + ymd(nd.ExDate) + "."
		if r.hasPollTemplate("autorenew") {
			text = r.pollText("autorenew", text, map[string]string{"name": nd.Name, "date": ymd(at), "exdate": ymd(nd.ExDate), "registrar": nd.ClID})
		}
		r.pollTo(PollAutoRenew, PollEventData{Class: "autorenew", Domain: nd.Name}, nd.ClID, text, nil, at)
		r.pushExDateIfDue(h, nd.Name, now)
	case ExDateExpire:
		if d.Transfer != nil && d.Transfer.Status == TrPending {
			r.closeTransferLocked(d, TrServerCancelled, at, MsgTransferCancelled)
			d = r.domains[ev.name]
		}
		text := "Domain " + d.Name + " expired."
		if r.hasPollTemplate("expiry") {
			text = r.pollText("expiry", text, map[string]string{"name": d.Name, "date": ymd(at), "exdate": ymd(d.ExDate), "registrar": d.ClID})
		}
		r.pollTo(PollExpiry, PollEventData{Class: "expiry", Domain: d.Name}, d.ClID, text, nil, at)
		nd := cloneDomain(d)
		nd.Grace = nil
		nd.Case = nil
		nd.UpDate = at
		nd.serverDelete = true
		// Expiry ignores delete prohibitions; the invariants forbid pendingDelete beside them, so they are dropped.
		nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool {
			return s == "clientDeleteProhibited" || s == "serverDeleteProhibited"
		})
		switch {
		case r.quarantine > 0:
			r.enterQuarantineLocked(nd, at, true)
			nd = r.domains[nd.Name]
			if !now.Before(nd.Quarantine.End) {
				heap.Push(h, event{nd.Quarantine.End, evQuarantineEnd, nd.Name})
			}
			return
		case r.rgp:
			nd.Statuses = append(nd.Statuses, "pendingDelete")
			slices.Sort(nd.Statuses)
			nd.DeleteAt = at
			nd.RGP = &RGPState{Status: RGPRedemptionPeriod}
		case r.deleteGrace > 0:
			nd.Statuses = append(nd.Statuses, "pendingDelete")
			slices.Sort(nd.Statuses)
			nd.DeleteAt = at
		default:
			r.pollPurge(nd, at)
			r.purgeDomainLocked(nd)
			return
		}
		r.domains[nd.Name] = nd
		if dl := r.domainDeadline(nd); !now.Before(dl) {
			if nd.RGP != nil {
				heap.Push(h, event{dl, evRGP, nd.Name})
			} else {
				heap.Push(h, event{dl, evNonRGPPurge, nd.Name})
			}
		}
	case ExDateOff:
		// exDate events are never queued when off (see exDateActive)
	}
}
