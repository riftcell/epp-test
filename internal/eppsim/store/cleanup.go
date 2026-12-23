package store

import (
	"maps"
	"slices"
	"time"
)

// CleanupContacts deletes every contact no domain references (Phase 31 D-11..D-15) and queues one contact_cleanup
// message per deleted contact to its sponsor. A non-empty registrar limits the pass to that sponsor's contacts. The
// result maps sponsor to the deleted ids, sorted. It is the manual trigger; the clock trigger shares cleanupLocked.
func (r *Registry) CleanupContacts(registrar string) (map[string][]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	return r.cleanupLocked(now, registrar), nil
}

// cleanupLocked runs one cleanup pass stamped at. Skipped contacts: referenced by a domain, with a delete
// prohibition, with a pending transfer, or referenced by a pending action. Caller holds r.mu (write).
func (r *Registry) cleanupLocked(at time.Time, registrar string) map[string][]string {
	out := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(r.contacts)) {
		c := r.contacts[id]
		if registrar != "" && c.ClID != registrar {
			continue
		}
		if r.contactLinked(id) || r.contactPendingRef(id) {
			continue
		}
		if c.Transfer != nil && c.Transfer.Status == TrPending {
			continue
		}
		if checkProhibited(c.Statuses, OpDelete, nil) != nil {
			continue
		}
		sponsor := c.ClID
		r.deleteContactLocked(id)
		out[sponsor] = append(out[sponsor], id)
		text := "Contact " + id + " was removed by registry cleanup."
		if r.hasPollTemplate("contact_cleanup") {
			text = r.pollText("contact_cleanup", text, map[string]string{"id": id, "date": ymd(at), "registrar": sponsor})
		}
		r.pollTo(PollContactCleanup, PollEventData{Class: "contact_cleanup", Domain: id}, sponsor, text, nil, at)
	}
	return out
}

// deleteContactLocked removes a contact. Caller holds r.mu (write) and has checked every precondition.
func (r *Registry) deleteContactLocked(id string) { delete(r.contacts, id) }

// floorIdx is floor((t-anchor)/every) for every > 0.
func floorIdx(t, anchor time.Time, every time.Duration) int64 {
	d := t.Sub(anchor)
	q := int64(d / every)
	if d%every < 0 {
		q--
	}
	return q
}

// cleanupTickLocked runs one cleanup when the clock has crossed a cleanup-interval boundary since the last check,
// however many boundaries were crossed (Phase 31 OQ5), stamped at the latest crossed boundary. Moving the clock
// backwards just rewinds the marker. Caller holds r.mu (write).
func (r *Registry) cleanupTickLocked(now time.Time) {
	if r.cleanupInterval <= 0 {
		return
	}
	idx := floorIdx(now, r.cleanupAnchor, r.cleanupInterval)
	switch {
	case idx > r.lastCleanupIdx:
		r.lastCleanupIdx = idx
		r.cleanupLocked(r.cleanupAnchor.Add(time.Duration(idx)*r.cleanupInterval), "")
	case idx < r.lastCleanupIdx:
		r.lastCleanupIdx = idx
	}
}
