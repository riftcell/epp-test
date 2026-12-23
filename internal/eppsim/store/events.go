package store

import (
	"container/heap"
	"maps"
	"slices"
	"strings"
	"time"
)

// evKind ranks event kinds; at equal times lower ranks run first (D-03).
type evKind int

const (
	evTransferDue        evKind = 1
	evContactTransferDue evKind = 2 // name is a contact id
	evExDate             evKind = 3
	evRGP                evKind = 4
	evNonRGPPurge        evKind = 5
	evScheduledDelete    evKind = 6
	evQuarantineEnd      evKind = 7
	evCaseHold           evKind = 8
	evCaseDelete         evKind = 9
)

// event is one scheduled lifecycle transition.
type event struct {
	at   time.Time
	kind evKind
	name string
}

// eventHeap is a min-heap ordered by (at, kind, name).
type eventHeap []event

func (h eventHeap) Len() int { return len(h) }
func (h eventHeap) Less(i, j int) bool {
	if c := h[i].at.Compare(h[j].at); c != 0 {
		return c < 0
	}
	if h[i].kind != h[j].kind {
		return h[i].kind < h[j].kind
	}
	return strings.Compare(h[i].name, h[j].name) < 0
}
func (h eventHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *eventHeap) Push(x any)   { *h = append(*h, x.(event)) } //nolint:errcheck // only events are pushed
func (h *eventHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

// collectDueLocked builds the heap of events due at or before now. Domains are scanned in name order so the
// result is deterministic. Caller holds r.mu.
func (r *Registry) collectDueLocked(now time.Time) *eventHeap {
	h := &eventHeap{}
	for _, name := range slices.Sorted(maps.Keys(r.domains)) {
		d := r.domains[name]
		if r.transferWindow > 0 && d.Transfer != nil && d.Transfer.Status == TrPending {
			if at := r.transferDeadline(d.Transfer); !now.Before(at) {
				heap.Push(h, event{at, evTransferDue, name})
			}
		}
		if r.exDateActive() && !d.ExDate.IsZero() && !now.Before(d.ExDate) && d.RGP == nil && d.DeleteAt.IsZero() {
			heap.Push(h, event{d.ExDate, evExDate, name})
		}
		if !d.DelDate.IsZero() && !now.Before(d.DelDate) {
			heap.Push(h, event{d.DelDate, evScheduledDelete, name})
		}
		if c := d.Case; c != nil && d.DeleteAt.IsZero() && d.RGP == nil && d.Quarantine == nil {
			if !c.Held && !now.Before(c.Deactivate) {
				heap.Push(h, event{c.Deactivate, evCaseHold, name})
			}
			if !now.Before(c.Delete) {
				heap.Push(h, event{c.Delete, evCaseDelete, name})
			}
		}
		if d.Quarantine != nil {
			if !now.Before(d.Quarantine.End) {
				heap.Push(h, event{d.Quarantine.End, evQuarantineEnd, name})
			}
			continue
		}
		if at := r.domainDeadline(d); !at.IsZero() && !now.Before(at) {
			if d.RGP != nil {
				heap.Push(h, event{at, evRGP, name})
			} else {
				heap.Push(h, event{at, evNonRGPPurge, name})
			}
		}
	}
	if r.transferWindow > 0 {
		for _, id := range slices.Sorted(maps.Keys(r.contacts)) {
			c := r.contacts[id]
			if c.Transfer != nil && c.Transfer.Status == TrPending {
				if at := r.transferDeadline(c.Transfer); !now.Before(at) {
					heap.Push(h, event{at, evContactTransferDue, id})
				}
			}
		}
	}
	return h
}

// pushEvent adds ev to h.
func pushEvent(h *eventHeap, ev event) { heap.Push(h, ev) }

// exDateActive reports whether expiry dates drive events (autorenew or expire mode).
func (r *Registry) exDateActive() bool {
	return r.exMode == ExDateAutoRenew || r.exMode == ExDateExpire
}

// exDateDue reports whether any live (not pendingDelete) domain has an exDate at or before now. O(n), only
// consulted when an exDate mode is on. Caller holds r.mu.
func (r *Registry) exDateDue(now time.Time) bool {
	for _, d := range r.domains {
		if !d.ExDate.IsZero() && !now.Before(d.ExDate) && d.RGP == nil && d.DeleteAt.IsZero() {
			return true
		}
	}
	return false
}

// scheduleNextEvent recomputes nextTransfer, nextPurge and nextEvent (their minimum). Caller holds r.mu.
func (r *Registry) scheduleNextEvent() {
	r.scheduleNextTransfer()
	r.scheduleNextPurge()
	r.setNextEvent()
}

// setNextEvent derives nextEvent from nextTransfer and nextPurge. Caller holds r.mu.
func (r *Registry) setNextEvent() {
	r.nextEvent = r.nextTransfer
	if !r.nextPurge.IsZero() && (r.nextEvent.IsZero() || r.nextPurge.Before(r.nextEvent)) {
		r.nextEvent = r.nextPurge
	}
}
