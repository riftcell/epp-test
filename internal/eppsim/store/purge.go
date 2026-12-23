package store

import (
	"container/heap"
	"time"
)

// expireLocked is the single lazy time hook (D-02, D-03): one chronological pass over (time, kind rank, name)
// events - transfer auto-approval, RGP transitions and non-RGP purges. Every exported command calls it first under
// the write lock. Caller holds r.mu (write).
func (r *Registry) expireLocked(now time.Time) {
	r.processDueLocked(now)
	r.cleanupTickLocked(now)
}

// processDueLocked is the event pass of expireLocked. Caller holds r.mu (write).
func (r *Registry) processDueLocked(now time.Time) {
	dueT := !r.nextTransfer.IsZero() && !now.Before(r.nextTransfer)
	dueP := !r.nextPurge.IsZero() && !now.Before(r.nextPurge)
	defer r.pruneGrace(now)
	dueX := r.exDateActive() && r.exDateDue(now)
	if !dueT && !dueP && !dueX {
		return
	}
	guard := map[string]int{}
	h := r.collectDueLocked(now)
	for h.Len() > 0 {
		ev := heap.Pop(h).(event) //nolint:errcheck // eventHeap holds only events
		if ev.kind == evContactTransferDue {
			r.contactTransferDueLocked(ev)
			continue
		}
		d, ok := r.domains[ev.name]
		if !ok {
			continue
		}
		switch ev.kind {
		case evContactTransferDue:
			// handled before the domain lookup
		case evTransferDue:
			if d.Transfer == nil || d.Transfer.Status != TrPending || !d.Transfer.ReDate.Add(r.transferWindow).Equal(ev.at) {
				continue
			}
			r.completeTransferLocked(d, TrServerApproved, ev.at, MsgTransferAutoApproved)
			r.pushExDateIfDue(h, ev.name, now)
		case evExDate:
			r.handleExDateLocked(ev, h, now, guard)
		case evRGP:
			if d.RGP == nil || r.domainDeadline(d).After(ev.at) {
				continue
			}
			lapse := d.RGP.Status == RGPPendingRestore
			lapseDate := r.domainDeadline(d)
			nd, _ := r.rgpStep(d, ev.at)
			if lapse {
				text := "Restore of domain " + d.Name + " failed."
				if r.hasPollTemplate("restore") {
					text = r.pollText("restore", text, map[string]string{"name": d.Name, "date": ymd(ev.at), "registrar": d.ClID, "result": "failed"})
				}
				r.pollTo(PollRestore, PollEventData{Class: "restore", Domain: d.Name}, d.ClID, text, &PanView{Name: d.Name, Result: false, Date: lapseDate}, ev.at)
			}
			if nd == nil {
				r.pollPurge(d, ev.at)
				r.purgeDomainLocked(d)
				continue
			}
			r.domains[ev.name] = nd
			if at := maxTime(r.domainDeadline(nd), ev.at); !now.Before(at) {
				heap.Push(h, event{at, evRGP, ev.name})
			}
		case evScheduledDelete:
			r.scheduledDeleteDueLocked(d, ev, h, now)
		case evCaseHold:
			r.caseHoldDueLocked(d, ev)
		case evCaseDelete:
			r.caseDeleteDueLocked(d, ev, h, now)
		case evQuarantineEnd:
			r.quarantineEndLocked(d, ev)
		case evNonRGPPurge:
			if d.RGP != nil || d.Quarantine != nil || d.DeleteAt.IsZero() || d.DeleteAt.Add(r.deleteGrace).After(ev.at) {
				continue
			}
			r.pollPurge(d, ev.at)
			r.purgeDomainLocked(d)
		}
	}
	r.scheduleNextEvent()
}

// purgeDomainLocked removes d. When the delete was started by expiry (serverDelete), subordinate hosts are
// cleaned up (assumption A3): unreferenced ones are deleted, still-referenced ones lose their addresses so the
// glue invariant holds. Caller holds r.mu.
func (r *Registry) purgeDomainLocked(d *Domain) {
	var subs []string
	if d.serverDelete {
		subs = r.subordinateHosts(d.Name)
	}
	r.unlinkDomain(d)
	delete(r.domains, d.Name)
	for _, hn := range subs {
		h := r.hosts[hn]
		if r.hostLinked(h) {
			h.Addrs = nil
		} else {
			delete(r.hosts, hn)
		}
	}
}

// nextDomainEventAt is domainDeadline or the scheduled delete date, whichever is earlier (zero = none).
func (r *Registry) nextDomainEventAt(d *Domain) time.Time {
	at := r.domainDeadline(d)
	if !d.DelDate.IsZero() && (at.IsZero() || d.DelDate.Before(at)) {
		at = d.DelDate
	}
	if c := d.Case; c != nil {
		ct := c.Delete
		if !c.Held {
			ct = c.Deactivate
		}
		if at.IsZero() || ct.Before(at) {
			at = ct
		}
	}
	return at
}

// scheduleNextPurge recomputes r.nextPurge as the earliest domainDeadline (delete-grace purge or RGP transition). Caller holds r.mu.
func (r *Registry) scheduleNextPurge() {
	r.nextPurge = time.Time{}
	for _, d := range r.domains {
		at := r.nextDomainEventAt(d)
		if at.IsZero() {
			continue
		}
		if r.nextPurge.IsZero() || at.Before(r.nextPurge) {
			r.nextPurge = at
		}
	}
}
