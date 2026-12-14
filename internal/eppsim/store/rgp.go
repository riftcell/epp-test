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
	nd := cloneDomain(d)
	nd.RGP = nil
	nd.DeleteAt = time.Time{}
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "pendingDelete" })
	nd.UpID, nd.UpDate = clID, now
	r.domains[nd.Name] = nd
	r.scheduleNextPurge()
	return r.view(nd), nil
}

// domainDeadline returns the next lazy transition time for d, or zero (Research "Deadline math in two places").
// RGP: redemptionPeriod -> DeleteAt+rgpRedemption; pendingRestore -> ResTime+rgpPendingRestore;
// pendingDelete -> PDStart+rgpPendingDelete. Non-RGP pendingDelete -> DeleteAt+deleteGrace.
func (r *Registry) domainDeadline(d *Domain) time.Time {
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

// advanceRGPLocked applies every RGP transition of d due at or before now, in event-time order, using event
// times (never now) as anchors so results do not depend on when the lazy hook fires. It returns the
// replacement domain (nil when purged) and whether anything changed. Caller holds r.mu (write).
func (r *Registry) advanceRGPLocked(d *Domain, now time.Time) (nd *Domain, changed bool) {
	cur := *d.RGP
	last := d.DeleteAt
loop:
	for {
		switch cur.Status {
		case RGPRedemptionPeriod:
			end := d.DeleteAt.Add(r.rgpRedemption)
			if now.Before(end) {
				break loop
			}
			cur = RGPState{Status: RGPPendingDelete, PDStart: maxTime(end, last)}
			last = cur.PDStart
		case RGPPendingRestore:
			dl := cur.ResTime.Add(r.rgpPendingRestore)
			if now.Before(dl) {
				break loop
			}
			cur = RGPState{Status: RGPRedemptionPeriod}
			last = dl
		case RGPPendingDelete:
			if now.Before(cur.PDStart.Add(r.rgpPendingDelete)) {
				break loop
			}
			return nil, true
		default:
			break loop
		}
	}
	if cur == *d.RGP {
		return d, false
	}
	nd = cloneDomain(d)
	nd.RGP = &cur
	return nd, true
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
