package store

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// expireLocked is the single lazy time hook (D-02, Phase 11 D-05): it auto-approves pending transfers whose
// ReDate+transferWindow <= now, then purges pendingDelete domains whose DeleteAt+deleteGrace <= now and advances RGP domains
// through redemptionPeriod / pendingRestore / pendingDelete / purge (D-06).
// Every exported command calls it first under the write lock. Caller holds r.mu (write).
func (r *Registry) expireLocked(now time.Time) {
	dueT := !r.nextTransfer.IsZero() && !now.Before(r.nextTransfer)
	dueP := !r.nextPurge.IsZero() && !now.Before(r.nextPurge)
	if dueT {
		r.autoApproveDueLocked(now)
	}
	if dueP {
		for _, name := range slices.Sorted(maps.Keys(r.domains)) {
			d := r.domains[name]
			if d.RGP != nil {
				nd, changed := r.advanceRGPLocked(d, now)
				switch {
				case nd == nil:
					r.unlinkDomain(d)
					delete(r.domains, name)
				case changed:
					r.domains[name] = nd
				}
				continue
			}
			if !d.DeleteAt.IsZero() && !now.Before(d.DeleteAt.Add(r.deleteGrace)) {
				r.unlinkDomain(d)
				delete(r.domains, name)
			}
		}
		r.scheduleNextPurge()
	}
}

// autoApproveDueLocked completes every due pending transfer as serverApproved at its deadline, in
// (deadline, name) order so msgIDs and authInfo draws are deterministic. Caller holds r.mu (write).
func (r *Registry) autoApproveDueLocked(now time.Time) {
	if r.transferWindow <= 0 {
		r.scheduleNextTransfer()
		return
	}
	type due struct {
		at   time.Time
		name string
	}
	var list []due
	for name, d := range r.domains {
		if d.Transfer != nil && d.Transfer.Status == TrPending {
			if at := d.Transfer.ReDate.Add(r.transferWindow); !now.Before(at) {
				list = append(list, due{at, name})
			}
		}
	}
	slices.SortFunc(list, func(a, b due) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	for _, x := range list {
		r.completeTransferLocked(r.domains[x.name], TrServerApproved, x.at, MsgTransferAutoApproved)
	}
	r.scheduleNextTransfer()
}

// scheduleNextPurge recomputes r.nextPurge as the earliest domainDeadline (delete-grace purge or RGP transition). Caller holds r.mu.
func (r *Registry) scheduleNextPurge() {
	r.nextPurge = time.Time{}
	for _, d := range r.domains {
		at := r.domainDeadline(d)
		if at.IsZero() {
			continue
		}
		if r.nextPurge.IsZero() || at.Before(r.nextPurge) {
			r.nextPurge = at
		}
	}
}
