package store

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CheckInvariants recomputes every derived fact from the stored objects and returns all violations
// joined with errors.Join, or nil (CORE-09). It takes the read lock and never purges, so it can run
// concurrently with commands. Exported so wire tests in package eppsim can call it via Server.global.
func (r *Registry) CheckInvariants() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.checkInvariantsLocked()
}

// checkInvariantsLocked is CheckInvariants without locking; caller holds r.mu (read or write).
func (r *Registry) checkInvariantsLocked() error {
	var errs []error
	bad := func(rule, format string, args ...any) {
		errs = append(errs, fmt.Errorf("invariant: %s: %s", rule, fmt.Sprintf(format, args...)))
	}

	domainNames := slices.Sorted(maps.Keys(r.domains))
	contactIDs := slices.Sorted(maps.Keys(r.contacts))
	hostNames := slices.Sorted(maps.Keys(r.hosts))

	// 1. map keys
	for _, k := range domainNames {
		if r.domains[k].Name != k {
			bad("map key", "domain %q stored as %q", r.domains[k].Name, k)
		}
	}
	for _, k := range contactIDs {
		if r.contacts[k].ID != k {
			bad("map key", "contact %q stored as %q", r.contacts[k].ID, k)
		}
	}
	for _, k := range hostNames {
		if r.hosts[k].Name != k {
			bad("map key", "host %q stored as %q", r.hosts[k].Name, k)
		}
	}

	// 2. domain references, 3. recomputed indexes
	wantC := map[string]map[string]struct{}{}
	wantH := map[*Host]map[string]struct{}{}
	for _, name := range domainNames {
		d := r.domains[name]
		if d.Registrant == "" || r.contacts[d.Registrant] == nil {
			bad("dangling registrant", "domain %s registrant %q", name, d.Registrant)
		}
		for _, c := range d.Contacts {
			if r.contacts[c.ID] == nil || !validContactType(c.Type) {
				bad("dangling contact", "domain %s contact %s/%q", name, c.Type, c.ID)
			}
		}
		if !slices.IsSortedFunc(d.Contacts, cmpDomainContact) {
			bad("contact order", "domain %s contacts not sorted", name)
		}
		for i := 1; i < len(d.Contacts); i++ {
			if d.Contacts[i] == d.Contacts[i-1] {
				bad("contact order", "domain %s duplicate contact %s/%s", name, d.Contacts[i].Type, d.Contacts[i].ID)
			}
		}
		seen := map[*Host]bool{}
		for _, h := range d.NS {
			if r.hosts[h.Name] != h {
				bad("stale host pointer", "domain %s references host %q which is not the stored object", name, h.Name)
			}
			if seen[h] {
				bad("duplicate nameserver", "domain %s lists host %q twice", name, h.Name)
			}
			seen[h] = true
		}
		// Seeds may hold any NS count (Phase 12 D-04: command policy is not enforced on loaded data); relaxedNS is
		// set by Load only when the snapshot contains such a domain, so unseeded registries keep the strict check.
		if !r.relaxedNS && !nsCountOK(len(d.NS)+len(d.NSAttr)) {
			bad("nameserver count", "domain %s has %d nameservers", name, len(d.NS)+len(d.NSAttr))
		}
		if len(d.NS) > 0 && len(d.NSAttr) > 0 {
			bad("nameserver forms", "domain %s mixes hostObj and hostAttr nameservers", name)
		}
		if len(d.NSAttr) > 0 && !r.hostAttr {
			bad("hostAttr mode", "domain %s has inline nameservers but host attr mode is off", name)
		}
		seenA := map[string]bool{}
		for _, a := range d.NSAttr {
			if n, err := NormalizeName(a.Name); err != nil || n != a.Name {
				bad("nameserver name", "domain %s inline nameserver %q is not normalised", name, a.Name)
			}
			if seenA[a.Name] {
				bad("duplicate nameserver", "domain %s lists inline nameserver %q twice", name, a.Name)
			}
			seenA[a.Name] = true
			for _, ip := range a.Addrs {
				if !ip.IsValid() {
					bad("nameserver address", "domain %s inline nameserver %q has an invalid address", name, a.Name)
				}
			}
		}
		if !r.relaxedNS {
			if err := attrGlue(name, d.NSAttr); err != nil {
				bad("nameserver glue", "domain %s: %v", name, err)
			}
		}
		if !slices.IsSortedFunc(d.NSAttr, func(a, b HostAttr) int { return strings.Compare(a.Name, b.Name) }) {
			bad("nameserver order", "domain %s inline nameservers not sorted", name)
		}
		addRef(wantC, d.Registrant, name)
		for _, c := range d.Contacts {
			addRef(wantC, c.ID, name)
		}
		for _, h := range d.NS {
			addRef(wantH, h, name)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(wantC)) {
		if !maps.Equal(wantC[id], r.contactRefs[id]) {
			bad("contactRefs", "contact %q want %v have %v", id, slices.Sorted(maps.Keys(wantC[id])), slices.Sorted(maps.Keys(r.contactRefs[id])))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(r.contactRefs)) {
		if _, ok := wantC[id]; !ok {
			bad("contactRefs", "contact %q has extra or empty entry %v", id, slices.Sorted(maps.Keys(r.contactRefs[id])))
		}
	}
	for h, want := range wantH {
		if !maps.Equal(want, r.hostRefs[h]) {
			bad("hostRefs", "host %q want %v have %v", h.Name, slices.Sorted(maps.Keys(want)), slices.Sorted(maps.Keys(r.hostRefs[h])))
		}
	}
	for h, have := range r.hostRefs {
		if _, ok := wantH[h]; !ok {
			bad("hostRefs", "host %q has extra or empty entry %v", h.Name, slices.Sorted(maps.Keys(have)))
		}
	}

	// 4. statuses
	for _, name := range domainNames {
		d := r.domains[name]
		if !slices.IsSorted(d.Statuses) || len(slices.Compact(slices.Clone(d.Statuses))) != len(d.Statuses) {
			bad("derived status", "domain %s statuses not sorted/unique: %v", name, d.Statuses)
		}
		for _, s := range d.Statuses {
			switch {
			case !contains(knownStatuses, s):
				bad("unexpected status", "domain %s unknown status %q", name, s)
			case s == "ok" || s == "inactive" || s == "linked":
				bad("derived status", "domain %s stores derived status %q", name, s)
			case !contains(DomainClientStatuses, s) && !contains(ServerStatuses, s) && s != "pendingDelete" && s != "pendingTransfer":
				bad("unexpected status", "domain %s status %q", name, s)
			}
		}
		pd := contains(d.Statuses, "pendingDelete")
		if pd == d.DeleteAt.IsZero() {
			bad("pendingDelete/DeleteAt", "domain %s pendingDelete=%v DeleteAt=%v", name, pd, d.DeleteAt)
		}
		if q := d.Quarantine; q != nil {
			if !pd || d.RGP != nil || !d.DelDate.IsZero() || d.DeleteAt.IsZero() {
				bad("quarantine", "domain %s quarantine inconsistent: pendingDelete=%v rgp=%v delDate=%v deleteAt=%v", name, pd, d.RGP != nil, d.DelDate, d.DeleteAt)
			}
		}
		if d.Withdrawn && (d.ClID != r.withdrawRegistrar || r.withdrawRegistrar == "" || pd || !d.DelDate.IsZero() || d.Transfer != nil && d.Transfer.Status == TrPending) {
			bad("withdrawn", "domain %s withdrawn inconsistent: clID=%q pendingDelete=%v delDate=%v", name, d.ClID, pd, d.DelDate)
		}
		if d.ZD != nil && !d.Withdrawn {
			bad("withdrawn", "domain %s has zd without withdrawn", name)
		}
		if pd && !d.DelDate.IsZero() {
			bad("scheduled delete", "domain %s has delDate %v with pendingDelete", name, d.DelDate)
		}
		if pd && (contains(d.Statuses, "clientDeleteProhibited") || contains(d.Statuses, "serverDeleteProhibited")) {
			bad("pendingDelete combination", "domain %s", name)
		}
	}
	for _, name := range domainNames {
		d := r.domains[name]
		if contains(d.Statuses, "pendingTransfer") && contains(d.Statuses, "pendingDelete") {
			bad("pendingTransfer combination", "domain %s", name)
		}
	}
	for _, id := range contactIDs {
		c := r.contacts[id]
		for _, s := range c.Statuses {
			if s == "ok" || s == "linked" || s == "inactive" {
				bad("derived status", "contact %s stores %q", id, s)
			}
		}
		if c.Case != nil {
			bad("derived status", "contact %s stored with a derived case view", id)
		}
		if c.Linked {
			bad("derived status", "contact %s stored with Linked=true", id)
		}
	}
	for _, id := range contactIDs {
		c := r.contacts[id]
		pending := c.Transfer != nil && c.Transfer.Status == TrPending
		if pending != contains(c.Statuses, "pendingTransfer") {
			bad("pendingTransfer", "contact %s pendingTransfer status %v but pending record %v", id, contains(c.Statuses, "pendingTransfer"), pending)
		}
		if !r.contactTransfer && c.Transfer != nil {
			bad("contact transfer", "contact %s has a transfer record with contact transfer disabled", id)
		}
		if t := c.Transfer; t != nil {
			switch t.Status {
			case TrPending:
				if t.ReID == "" || t.ReID == c.ClID || t.AcID != c.ClID {
					bad("transfer record", "contact %s pending record re=%q ac=%q clID=%q", id, t.ReID, t.AcID, c.ClID)
				}
				if r.transferWindow > 0 {
					if at := r.transferDeadline(t); r.nextTransfer.IsZero() || r.nextTransfer.After(at) {
						bad("nextTransfer", "nextTransfer %v but pending contact %s deadline %v", r.nextTransfer, id, at)
					}
				}
			case TrClientApproved, TrServerApproved:
				if c.ClID != t.ReID {
					bad("transfer record", "contact %s approved but sponsor %q != requester %q", id, c.ClID, t.ReID)
				}
			case TrClientRejected, TrClientCancelled, TrServerCancelled:
				if c.ClID != t.AcID {
					bad("transfer record", "contact %s %s but sponsor %q != %q", id, t.Status, c.ClID, t.AcID)
				}
			default:
				bad("transfer record", "contact %s unknown status %q", id, t.Status)
			}
		}
		if !c.TrDate.IsZero() && c.Transfer == nil {
			bad("dates", "contact %s trDate without transfer record", id)
		}
	}
	for _, name := range hostNames {
		h := r.hosts[name]
		for _, s := range h.Statuses {
			if s == "ok" || s == "linked" || s == "inactive" {
				bad("derived status", "host %s stores %q", name, s)
			}
		}
		if h.Linked {
			bad("derived status", "host %s stored with Linked=true", name)
		}
		// 5. glue
		if len(h.Addrs) > 0 && r.parentOf(name) == "" {
			bad("orphaned glue", "host %s has addresses but no parent domain", name)
		}
	}

	// 6. ROIDs
	checkROIDs := func(kind string, roids []string, format string, limit int) {
		seen := map[string]bool{}
		for _, roid := range roids {
			if seen[roid] {
				bad("roid", "%s ROID %q duplicated", kind, roid)
			}
			seen[roid] = true
			num, ok := strings.CutSuffix(roid, "-MOCK")
			num = strings.TrimPrefix(num, format)
			n, err := strconv.Atoi(num)
			if !ok || err != nil || n < 1 || n > limit {
				bad("roid", "%s ROID %q invalid (counter %d)", kind, roid, limit)
			}
		}
	}
	var dr, cr, hr []string
	for _, name := range domainNames {
		dr = append(dr, r.domains[name].ROID)
	}
	for _, id := range contactIDs {
		cr = append(cr, r.contacts[id].ROID)
	}
	for _, name := range hostNames {
		hr = append(hr, r.hosts[name].ROID)
	}
	checkROIDs("domain", dr, "", r.nextDomain)
	checkROIDs("contact", cr, "C", r.nextContact)
	checkROIDs("host", hr, "H", r.nextHost)

	// 7. limits
	if r.maxObjects > 0 && r.count() > r.maxObjects {
		bad("max-objects", "%d objects exceed limit %d", r.count(), r.maxObjects)
	}

	// 8. purge bookkeeping
	var earliest time.Time
	for _, name := range domainNames {
		d := r.domains[name]
		if at := r.domainDeadline(d); !at.IsZero() && (earliest.IsZero() || at.Before(earliest)) {
			earliest = at
		}
	}
	if !earliest.IsZero() && (r.nextPurge.IsZero() || r.nextPurge.After(earliest)) {
		bad("nextPurge", "nextPurge %v but earliest domain deadline at %v", r.nextPurge, earliest)
	}

	// 8b. verification cases
	for _, name := range domainNames {
		c := r.domains[name].Case
		if c == nil {
			continue
		}
		d := r.domains[name]
		if !c.Delete.After(c.Deactivate) || c.Opened.After(c.Deactivate) {
			bad("case", "domain %s case deadlines out of order (opened %v, deactivate %v, delete %v)", name, c.Opened, c.Deactivate, c.Delete)
		}
		if c.HoldAdded && (!c.Held || !contains(d.Statuses, "serverHold")) {
			bad("case", "domain %s case owns serverHold that is not set", name)
		}
	}

	// 9. dates
	for _, name := range domainNames {
		d := r.domains[name]
		if d.ExDate.Before(d.CrDate) || (!d.UpDate.IsZero() && d.UpDate.Before(d.CrDate)) {
			bad("dates", "domain %s cr=%v up=%v ex=%v", name, d.CrDate, d.UpDate, d.ExDate)
		}
		if !d.TrDate.IsZero() && d.TrDate.Before(d.CrDate) {
			bad("dates", "domain %s trDate %v before crDate %v", name, d.TrDate, d.CrDate)
		}
		if !d.TrDate.IsZero() && d.Transfer == nil {
			bad("dates", "domain %s trDate without transfer record", name)
		}
	}
	for _, id := range contactIDs {
		if c := r.contacts[id]; !c.UpDate.IsZero() && c.UpDate.Before(c.CrDate) {
			bad("dates", "contact %s cr=%v up=%v", id, c.CrDate, c.UpDate)
		}
	}
	for _, name := range hostNames {
		if h := r.hosts[name]; !h.UpDate.IsZero() && h.UpDate.Before(h.CrDate) {
			bad("dates", "host %s cr=%v up=%v", name, h.CrDate, h.UpDate)
		}
	}
	// 10. transfer records, 11. transfer bookkeeping
	var earliestT time.Time
	for _, name := range domainNames {
		d := r.domains[name]
		pt := contains(d.Statuses, "pendingTransfer")
		open := d.Transfer != nil && d.Transfer.Status == TrPending
		if a, ok := r.pendingActions[name]; ok && a.Kind == PendingKindTransfer {
			open = !open // gate-pending: pendingTransfer without a record
		}
		if pt != open {
			bad("pendingTransfer/record", "domain %s pendingTransfer=%v open record=%v", name, pt, open)
		}
		if d.Transfer == nil {
			continue
		}
		t := d.Transfer
		switch t.Status {
		case TrPending:
			if t.ReID == "" || t.ReID == d.ClID || t.AcID != d.ClID || t.Months < 12 || t.Months > maxRegistrationMonths {
				bad("transfer record", "domain %s pending record re=%q ac=%q clID=%q months=%d", name, t.ReID, t.AcID, d.ClID, t.Months)
			}
			if at := t.ReDate.Add(r.transferWindow); earliestT.IsZero() || at.Before(earliestT) {
				earliestT = at
			}
		case TrClientApproved, TrServerApproved:
			if d.ClID != t.ReID {
				bad("transfer record", "domain %s approved but sponsor %q != requester %q", name, d.ClID, t.ReID)
			}
		case TrClientRejected, TrClientCancelled, TrServerCancelled:
			if d.ClID != t.AcID {
				bad("transfer record", "domain %s %s but sponsor %q != %q", name, t.Status, d.ClID, t.AcID)
			}
		default:
			bad("transfer record", "domain %s unknown status %q", name, t.Status)
		}
	}
	if r.transferWindow <= 0 {
		if !r.nextTransfer.IsZero() {
			bad("nextTransfer", "nextTransfer %v set with transfer window disabled", r.nextTransfer)
		}
	} else if !earliestT.IsZero() && (r.nextTransfer.IsZero() || r.nextTransfer.After(earliestT)) {
		bad("nextTransfer", "nextTransfer %v but earliest pending transfer deadline %v", r.nextTransfer, earliestT)
	}

	// 12. poll queues
	seenMsg := map[int]bool{}
	for _, cl := range slices.Sorted(maps.Keys(r.queues)) {
		q := r.queues[cl]
		if len(q) == 0 {
			bad("poll queue", "empty queue stored for %s", cl)
		}
		if r.maxQueue > 0 && len(q) > r.maxQueue {
			bad("poll queue", "queue for %s has %d messages, max %d", cl, len(q), r.maxQueue)
		}
		for i, m := range q {
			if i > 0 && m.ID <= q[i-1].ID {
				bad("poll queue", "queue for %s msgIDs not increasing at %d", cl, m.ID)
			}
			if m.ID < 1 || m.ID > r.nextMsg {
				bad("poll queue", "queue for %s msgID %d outside 1..%d", cl, m.ID, r.nextMsg)
			}
			if seenMsg[m.ID] {
				bad("poll queue", "msgID %d duplicated across queues", m.ID)
			}
			seenMsg[m.ID] = true
		}
	}

	// 13. DNSSEC
	for _, name := range domainNames {
		d := r.domains[name]
		for i, rec := range d.DS {
			if slices.Contains(d.DS[:i], rec) {
				bad("ds duplicate", "domain %s lists DS record %s twice", name, dsLabel(rec))
			}
			if err := validDSSyntax(rec); err != nil {
				bad("ds syntax", "domain %s: %v", name, err)
			}
			if rec.Digest != strings.ToUpper(rec.Digest) {
				bad("ds syntax", "domain %s DS digest %q is not upper-case", name, rec.Digest)
			}
		}
		if !r.relaxedDS && r.maxDS > 0 && len(d.DS) > r.maxDS {
			bad("ds count", "domain %s has %d DS records, max %d", name, len(d.DS), r.maxDS)
		}
		if d.MaxSigLife < 0 || (d.MaxSigLife > 0 && len(d.DS) == 0) {
			bad("maxSigLife", "domain %s has maxSigLife %d with %d DS records", name, d.MaxSigLife, len(d.DS))
		}
	}

	// 14. RGP
	for _, name := range domainNames {
		d := r.domains[name]
		pd := contains(d.Statuses, "pendingDelete")
		switch {
		case d.RGP != nil && !pd:
			bad("rgp/pendingDelete", "domain %s has RGP state without pendingDelete", name)
		case r.rgp && pd && d.RGP == nil:
			bad("rgp missing", "domain %s is pendingDelete without RGP state while RGP is on", name)
		case !r.rgp && d.RGP != nil:
			bad("rgp disabled", "domain %s has RGP state while RGP is off", name)
		}
		if d.RGP == nil {
			continue
		}
		g := d.RGP
		if g.Status != RGPRedemptionPeriod && g.Status != RGPPendingRestore && g.Status != RGPPendingDelete {
			bad("rgp status", "domain %s has unknown rgp status %q", name, g.Status)
		}
		if (g.Status == RGPPendingRestore) == g.ResTime.IsZero() {
			bad("rgp resTime", "domain %s rgp status %q resTime %v", name, g.Status, g.ResTime)
		}
		if (g.Status == RGPPendingDelete) == g.PDStart.IsZero() {
			bad("rgp pdStart", "domain %s rgp status %q pdStart %v", name, g.Status, g.PDStart)
		}
		if (!g.ResTime.IsZero() && g.ResTime.Before(d.DeleteAt)) || (!g.PDStart.IsZero() && g.PDStart.Before(d.DeleteAt)) {
			bad("rgp dates", "domain %s rgp resTime/pdStart before deleteAt %v", name, d.DeleteAt)
		}
	}
	return errors.Join(errs...)
}

func cmpDomainContact(a, b DomainContact) int {
	if c := strings.Compare(a.Type, b.Type); c != 0 {
		return c
	}
	return strings.Compare(a.ID, b.ID)
}
