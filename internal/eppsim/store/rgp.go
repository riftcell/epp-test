package store

import (
	"slices"
	"time"
)

// RGP sub-states reported in rgp:rgpStatus (RFC 3915; delete-side values only, D-05).
const (
	RGPRedemptionPeriod = "redemptionPeriod"
	RGPPendingRestore   = "pendingRestore"
	RGPPendingDelete    = "pendingDelete"
)

// Default RGP periods (gTLD values, D-02).
const (
	DefaultRGPRedemption     = 30 * 24 * time.Hour
	DefaultRGPPendingDelete  = 5 * 24 * time.Hour
	DefaultRGPPendingRestore = 7 * 24 * time.Hour
)

// RGPState is a domain's place in the RGP delete lifecycle. Domain.DeleteAt is the delete time (delTime) and the
// redemption anchor; it is not reset when a pendingRestore lapses (documented mock policy, Research OQ3).
// Replace-only: never mutate a stored RGPState in place.
type RGPState struct {
	Status  string    // RGPRedemptionPeriod | RGPPendingRestore | RGPPendingDelete
	ResTime time.Time // restore request time; set only while pendingRestore
	PDStart time.Time // start of the pendingDelete sub-state; set only in that sub-state
}

// RestoreMode returns how rgp:restore completes: report (two-step, default) or request (restores at once).
func (r *Registry) RestoreMode() RestoreMode {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.restoreMode == "" {
		return RestoreModeReport
	}
	return r.restoreMode
}

// RGPEnabled reports whether the RGP lifecycle is on.
func (r *Registry) RGPEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rgp
}

// restoreGate runs the shared checks of RestoreRequest/RestoreReport and returns the domain. It deliberately
// does not call checkProhibited: a pendingDelete domain is exactly what restore operates on (Research Pitfall 2).
// Caller holds r.mu (write).
func (r *Registry) restoreGate(clID, name, want string) (*Domain, error) {
	if !r.rgp {
		return nil, errf(KindUnimplemented, "rgp:restore", "RGP is not enabled on this server (--rgp)")
	}
	n, err := NormalizeName(name)
	if err != nil {
		return nil, err
	}
	d, ok := r.domains[n]
	if !ok {
		return nil, errf(KindNotFound, n, "domain does not exist")
	}
	if d.ClID != clID {
		return nil, errf(KindNotSponsor, n, "only the sponsoring registrar may restore this domain")
	}
	if d.RGP == nil || d.RGP.Status != want {
		cur := "ok"
		if d.RGP != nil {
			cur = d.RGP.Status
		}
		return nil, errf(KindProhibited, cur, "domain is not in "+want)
	}
	return d, nil
}

// RestoreRequest moves a redemptionPeriod domain to pendingRestore (RFC 3915 op="request").
// Wrong state is 2304 (KindProhibited): RFC 3915 assigns no code and 2105 means "not eligible for renewal".
func (r *Registry) RestoreRequest(clID, name string) (DomainView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	d, err := r.restoreGate(clID, name, RGPRedemptionPeriod)
	if err != nil {
		return DomainView{}, err
	}
	if r.restoreMode == RestoreModeRequest {
		// Request-only registries restore on the request itself; no pendingRestore and no report step.
		return r.completeRestoreLocked(d, clID, now)
	}
	nd := cloneDomain(d)
	nd.RGP = &RGPState{Status: RGPPendingRestore, ResTime: now}
	nd.UpID, nd.UpDate = clID, now
	r.domains[nd.Name] = nd
	r.scheduleNextPurge()
	return r.view(nd), nil
}

// RestoreReport completes a pendingRestore domain (RFC 3915 op="report"): pendingDelete and the RGP state are
// removed and nothing else changes (D-09; exDate untouched, no renew, no poll message per D-12).
func (r *Registry) RestoreReport(clID, name string) (DomainView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	d, err := r.restoreGate(clID, name, RGPPendingRestore)
	if err != nil {
		return DomainView{}, err
	}
	return r.completeRestoreLocked(d, clID, now)
}

// completeRestoreLocked finishes a restore: RGP state, delete time and pendingDelete are removed, an expired exDate
// is rolled forward, and the RESTORE poll is queued. Shared by report mode (op=report) and request mode (op=request).
// Caller holds r.mu (write).
func (r *Registry) completeRestoreLocked(d *Domain, clID string, now time.Time) (DomainView, error) {
	nd := cloneDomain(d)
	nd.RGP = nil
	nd.DeleteAt = time.Time{}
	nd.serverDelete = false
	if r.exMode == ExDateExpire {
		// An expired domain restored with its exDate still in the past would expire again at once; roll it forward.
		for !nd.ExDate.After(now) {
			nd.ExDate = AddMonths(nd.ExDate, 12)
		}
	}
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "pendingDelete" })
	nd.UpID, nd.UpDate = clID, now
	r.domains[nd.Name] = nd
	text := "Domain " + nd.Name + " restored."
	if r.hasPollTemplate("restore") {
		text = r.pollText("restore", text, map[string]string{"name": nd.Name, "date": ymd(now), "registrar": nd.ClID, "result": "restored"})
	}
	r.pollTo(PollRestore, PollEventData{Class: "restore", Domain: nd.Name}, nd.ClID, text, &PanView{Name: nd.Name, Result: true, Date: now}, now)
	r.scheduleNextPurge()
	return r.view(nd), nil
}

// domainDeadline returns the next lazy transition time for d, or zero (Research "Deadline math in two places").
// RGP: redemptionPeriod -> DeleteAt+rgpRedemption; pendingRestore -> ResTime+rgpPendingRestore;
// pendingDelete -> PDStart+rgpPendingDelete. Non-RGP pendingDelete -> DeleteAt+deleteGrace.
func (r *Registry) domainDeadline(d *Domain) time.Time {
	if d.Quarantine != nil {
		return d.Quarantine.End
	}
	if d.RGP != nil {
		switch d.RGP.Status {
		case RGPRedemptionPeriod:
			return d.DeleteAt.Add(r.rgpRedemption)
		case RGPPendingRestore:
			return d.RGP.ResTime.Add(r.rgpPendingRestore)
		case RGPPendingDelete:
			return d.RGP.PDStart.Add(r.rgpPendingDelete)
		}
		return time.Time{}
	}
	if d.DeleteAt.IsZero() {
		return time.Time{}
	}
	return d.DeleteAt.Add(r.deleteGrace)
}

// rgpTransition records one RGP step: the event time and the state entered ("" when purged).
type rgpTransition struct {
	at time.Time
	to string // RGPRedemptionPeriod | RGPPendingDelete | RGPPurge
}

// RGPPurge is the pseudo-state reported when a pendingDelete domain is purged.
const RGPPurge = "purge"

// rgpStep applies exactly one RGP transition of d at event time at (never now). It returns the replacement
// domain (nil when purged) and the transition. Caller holds r.mu (write).
func (r *Registry) rgpStep(d *Domain, at time.Time) (*Domain, rgpTransition) {
	cur := *d.RGP
	var tr rgpTransition
	switch cur.Status {
	case RGPRedemptionPeriod:
		cur = RGPState{Status: RGPPendingDelete, PDStart: at}
		tr = rgpTransition{at, RGPPendingDelete}
	case RGPPendingRestore:
		cur = RGPState{Status: RGPRedemptionPeriod}
		tr = rgpTransition{at, RGPRedemptionPeriod}
	default:
		return nil, rgpTransition{at, RGPPurge}
	}
	nd := cloneDomain(d)
	nd.RGP = &cur
	return nd, tr
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
