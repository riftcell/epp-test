package store

import (
	"container/heap"
	"slices"
	"time"
)

// QuarantineState marks a domain in the EURid quarantine: pendingDelete and serverHold are shown, only the last
// sponsor may restore it by renew, and it is purged at End. Replace-only like RGPState.
type QuarantineState struct {
	Start, End time.Time
}

// DeleteOptions selects the scheduled-delete variants of domain delete. The zero value is a plain delete.
type DeleteOptions struct {
	Schedule *time.Time // keep the domain active and delete it at this date
	Cancel   bool       // remove a scheduled delete
	AtExpiry bool       // keep the domain active and delete it at its exDate (nic.at scheduledate=expiration)
}

// enterQuarantineLocked puts d into quarantine at time at. byExpiry marks a server-initiated delete (expiry or
// a due scheduled delete): delete prohibitions are dropped and subordinate hosts are cleaned up at purge. The
// domain keeps its references until the purge. Caller holds r.mu (write).
func (r *Registry) enterQuarantineLocked(d *Domain, at time.Time, byExpiry bool) {
	nd := cloneDomain(d)
	nd.Grace = nil
	nd.Case = nil
	nd.DelDate = time.Time{}
	nd.serverDelete = byExpiry || nd.serverDelete
	if byExpiry {
		nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool {
			return s == "clientDeleteProhibited" || s == "serverDeleteProhibited"
		})
	}
	if !slices.Contains(nd.Statuses, "pendingDelete") {
		nd.Statuses = append(nd.Statuses, "pendingDelete")
	}
	slices.Sort(nd.Statuses)
	nd.DeleteAt = at
	nd.UpDate = at
	nd.Quarantine = &QuarantineState{Start: at, End: at.Add(r.quarantine)}
	r.domains[nd.Name] = nd
	r.scheduleNextPurge()
}

// scheduledDeleteDueLocked runs a due scheduled delete: quarantine when on, otherwise a server purge. Effects are
// stamped with the event time. Caller holds r.mu (write).
func (r *Registry) scheduledDeleteDueLocked(d *Domain, ev event, h *eventHeap, now time.Time) {
	if !d.DeleteAt.IsZero() || !d.DelDate.Equal(ev.at) {
		return
	}
	if d.Transfer != nil && d.Transfer.Status == TrPending {
		r.closeTransferLocked(d, TrServerCancelled, ev.at, MsgTransferCancelled)
		d = r.domains[ev.name]
	}
	if r.quarantine > 0 {
		r.enterQuarantineLocked(d, ev.at, true)
		if nd := r.domains[ev.name]; !now.Before(nd.Quarantine.End) {
			heap.Push(h, event{nd.Quarantine.End, evQuarantineEnd, ev.name})
		}
		return
	}
	nd := cloneDomain(d)
	nd.serverDelete = true
	r.purgeDomainLocked(nd)
}

// quarantineEndLocked purges a domain whose quarantine ended and queues the always-on purge message to its last
// sponsor. Caller holds r.mu (write).
func (r *Registry) quarantineEndLocked(d *Domain, ev event) {
	if d.Quarantine == nil || !d.Quarantine.End.Equal(ev.at) {
		return
	}
	text := "Domain " + d.Name + " was purged at the end of quarantine."
	if r.hasPollTemplate("quarantine_purge") {
		text = r.pollText("quarantine_purge", text, map[string]string{"name": d.Name, "date": ymd(ev.at), "registrar": d.ClID})
	}
	r.pollAlways(PollEventData{Class: "quarantine_purge", Domain: d.Name}, d.ClID, text, ev.at)
	r.purgeDomainLocked(d)
}

// DeleteDomainOpts deletes, schedules or cancels the delete of a domain. A plain delete deletes, marks
// pendingDelete for DeleteGrace, enters quarantine (answered as completed) or, with RGP on (which wins over
// DeleteGrace per D-03), enters redemptionPeriod; pending reports RGP and delete-grace (handler answers 1001).
// Check order: lookup, sponsor, cancel, schedule, plain delete.
func (r *Registry) DeleteDomainOpts(clID, name string, opts DeleteOptions) (pending bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return false, err
	}
	d, ok := r.domains[n]
	if !ok {
		return false, errf(KindNotFound, n, "domain does not exist")
	}
	if d.ClID != clID {
		return false, errf(KindNotSponsor, n, "only the sponsoring registrar may delete this domain")
	}
	if opts.Cancel && opts.Schedule != nil {
		return false, errf(KindCommandSyntax, n, "schedule and cancel cannot be combined")
	}
	if opts.Cancel {
		if d.Quarantine != nil {
			return false, errf(KindProhibited, "quarantine", "domain is in quarantine; delete cannot be cancelled")
		}
		if d.DelDate.IsZero() {
			return false, errf(KindProhibited, n, "no scheduled delete to cancel")
		}
		nd := cloneDomain(d)
		nd.DelDate = time.Time{}
		nd.UpID, nd.UpDate = clID, now
		r.domains[nd.Name] = nd
		r.scheduleNextPurge()
		return false, nil
	}
	if err := checkProhibited(d.Statuses, OpDelete, nil); err != nil {
		return false, err
	}
	if subs := r.subordinateHosts(d.Name); len(subs) > 0 {
		return false, errf(KindAssociation, subs[0], "domain has subordinate host "+subs[0])
	}
	if opts.AtExpiry {
		if !d.DelDate.IsZero() {
			return false, errf(KindProhibited, n, "domain already has a scheduled delete")
		}
		if !d.ExDate.After(now) {
			return false, errf(KindRange, "exDate", "the expiry date is not in the future, nothing to schedule")
		}
		nd := cloneDomain(d)
		nd.DelDate = d.ExDate
		nd.UpID, nd.UpDate = clID, now
		r.domains[nd.Name] = nd
		r.scheduleNextPurge()
		return false, nil
	}
	if at := opts.Schedule; at != nil {
		when := at.UTC()
		if !when.After(now) {
			return false, errf(KindRange, "delDate", "delDate must be in the future")
		}
		if when.After(d.ExDate) {
			return false, errf(KindRange, "delDate", "delDate must not be later than the expiry date")
		}
		nd := cloneDomain(d)
		nd.DelDate = when
		nd.UpID, nd.UpDate = clID, now
		r.domains[nd.Name] = nd
		r.scheduleNextPurge()
		return false, nil
	}
	if r.grace && addPeriodActive(d, now) {
		// LIFE-03: delete inside the add grace period purges at once (full refund, no redemption).
		r.unlinkDomain(d)
		delete(r.domains, d.Name)
		return false, nil
	}
	if r.quarantine > 0 {
		nd := cloneDomain(d)
		nd.UpID = clID
		r.enterQuarantineLocked(nd, now, false)
		return false, nil
	}
	if r.rgp {
		nd := cloneDomain(d)
		nd.Grace = nil
		nd.Case = nil
		nd.DelDate = time.Time{}
		nd.Statuses = append(nd.Statuses, "pendingDelete")
		slices.Sort(nd.Statuses)
		nd.DeleteAt = now
		nd.RGP = &RGPState{Status: RGPRedemptionPeriod}
		nd.UpID, nd.UpDate = clID, now
		r.domains[nd.Name] = nd
		r.scheduleNextPurge()
		return true, nil
	}
	if r.deleteGrace <= 0 {
		r.unlinkDomain(d)
		delete(r.domains, d.Name)
		return false, nil
	}
	nd := cloneDomain(d)
	nd.Grace = nil
	nd.Case = nil
	nd.DelDate = time.Time{}
	nd.Statuses = append(nd.Statuses, "pendingDelete")
	slices.Sort(nd.Statuses)
	nd.DeleteAt = now
	nd.UpID = clID
	nd.UpDate = now
	// references are kept: the registrant/hosts stay linked until the purge
	r.domains[nd.Name] = nd
	r.scheduleNextPurge()
	return true, nil
}

// restoreFromQuarantineLocked is the renew of a quarantined domain: the last sponsor with a matching curExpDate
// reactivates it with exDate = curExpDate + period. Everything else (sponsor, contacts, nameservers, client
// statuses) is kept. Caller holds r.mu (write).
func (r *Registry) restoreFromQuarantineLocked(d *Domain, clID string, in DomainRenew, now time.Time) (DomainView, error) {
	if d.ClID != clID {
		return DomainView{}, errf(KindNotSponsor, d.Name, "only the sponsoring registrar may renew this domain")
	}
	if err := checkCurExpDate(in.CurExpDate, d.ExDate); err != nil {
		return DomainView{}, err
	}
	months, err := periodToMonths(in.Period, in.PeriodUnit)
	if err != nil {
		return DomainView{}, err
	}
	newEx := AddMonths(d.ExDate, months)
	if newEx.After(AddMonths(now, maxRegistrationMonths)) {
		return DomainView{}, errf(KindPolicy, "domain:period", "renewal would extend the registration beyond 10 years")
	}
	nd := cloneDomain(d)
	nd.Quarantine = nil
	nd.DeleteAt = time.Time{}
	nd.serverDelete = false
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "pendingDelete" })
	if r.exDateActive() {
		// A restored expiry-origin domain with its exDate still in the past would expire again at once.
		for !newEx.After(now) {
			newEx = AddMonths(newEx, 12)
		}
	}
	nd.ExDate = newEx
	nd.UpID, nd.UpDate = clID, now
	r.openGrace(nd, RGPRenewPeriod, now)
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	r.scheduleNextPurge()
	return r.view(nd), nil
}
