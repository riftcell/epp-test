package store

import (
	"slices"
	"time"
)

// VerificationCase is an open registry verification case on a domain. At Deactivate the registry puts
// serverHold on the domain, at Delete it deletes the domain, both on the virtual clock. Replace-only like
// RGPState: a changed case is a new value on a cloned domain.
type VerificationCase struct {
	Opened     time.Time
	Deactivate time.Time // serverHold deadline
	Delete     time.Time // deletion deadline
	Held       bool      // the hold step has run
	HoldAdded  bool      // the case owns serverHold (false when it already existed)
}

// CaseDeadline is one deadline of a case. At wins when non-zero; otherwise After counts from the opening
// (deactivation) or from the deactivation time (deletion). The zero value is unset.
type CaseDeadline struct {
	After time.Duration
	At    time.Time
}

func (c CaseDeadline) set() bool { return c.After > 0 || !c.At.IsZero() }

// CaseDefaults are the deadlines used when OpenCase is given none. The zero value means no defaults.
type CaseDefaults struct {
	Deactivate      time.Duration // from opening to serverHold
	DeleteAfterHold time.Duration // from serverHold to deletion
}

func (c CaseDefaults) zero() bool { return c.Deactivate <= 0 && c.DeleteAfterHold <= 0 }

// OpenCase opens a verification case on a domain. Deadlines may be absolute or durations; with neither given
// the store defaults apply (open+Deactivate, then DeleteAfterHold later). One case per domain.
func (r *Registry) OpenCase(domain string, deactivate, deletion CaseDeadline) (VerificationCase, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(domain)
	if err != nil {
		return VerificationCase{}, err
	}
	d, ok := r.domains[n]
	if !ok {
		return VerificationCase{}, errf(KindNotFound, n, "domain does not exist")
	}
	if !d.DeleteAt.IsZero() || d.RGP != nil || d.Quarantine != nil {
		return VerificationCase{}, errf(KindProhibited, n, "domain is pendingDelete")
	}
	if d.Case != nil {
		return VerificationCase{}, errf(KindPolicy, n, "verification case already open")
	}
	var deact, del time.Time
	switch {
	case !deactivate.set() && !deletion.set():
		if r.caseDefaults.zero() {
			return VerificationCase{}, errf(KindMissing, n, "verification deadlines required")
		}
		deact = now.Add(r.caseDefaults.Deactivate)
		del = deact.Add(r.caseDefaults.DeleteAfterHold)
	case !deactivate.set() || !deletion.set():
		return VerificationCase{}, errf(KindMissing, n, "both verification deadlines are required")
	default:
		deact = resolveDeadline(deactivate, now)
		del = resolveDeadline(deletion, deact)
	}
	if deact.Before(now) {
		return VerificationCase{}, errf(KindSyntax, n, "deactivation deadline is in the past")
	}
	if !del.After(deact) {
		return VerificationCase{}, errf(KindSyntax, n, "deletion deadline must be after the deactivation deadline")
	}
	nd := cloneDomain(d)
	nd.Case = &VerificationCase{Opened: now, Deactivate: deact, Delete: del}
	r.domains[nd.Name] = nd
	r.scheduleNextPurge()
	r.casePollLocked("open", nd, *nd.Case, now)
	return *nd.Case, nil
}

func resolveDeadline(c CaseDeadline, from time.Time) time.Time {
	if !c.At.IsZero() {
		return c.At.UTC()
	}
	return from.Add(c.After)
}

// ReportCase closes the open case on a domain as a success report: the hold is lifted when the case added it
// and the deletion is cancelled.
func (r *Registry) ReportCase(domain string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(domain)
	if err != nil {
		return err
	}
	d, ok := r.domains[n]
	if !ok {
		return errf(KindNotFound, n, "domain does not exist")
	}
	if d.Case == nil {
		return errf(KindNotFound, n, "no open verification case")
	}
	r.closeCaseLocked(d, now)
	return nil
}

// closeCaseLocked ends d's case: serverHold goes only when the case added it. Caller holds r.mu (write).
func (r *Registry) closeCaseLocked(d *Domain, at time.Time) (*Domain, bool) {
	if d.Case == nil {
		return d, false
	}
	nd := cloneDomain(d)
	old := *d.Case
	if nd.Case.Held && nd.Case.HoldAdded {
		nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "serverHold" })
	}
	nd.Case = nil
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	r.scheduleNextPurge()
	r.casePollLocked("close", nd, old, at)
	return nd, true
}

// caseHoldDueLocked puts serverHold on a domain at the deactivation deadline. Caller holds r.mu (write).
func (r *Registry) caseHoldDueLocked(d *Domain, ev event) {
	if d.Case == nil || d.Case.Held || !d.Case.Deactivate.Equal(ev.at) {
		return
	}
	nd := cloneDomain(d)
	nd.Case.Held = true
	if !slices.Contains(nd.Statuses, "serverHold") {
		nd.Statuses = append(nd.Statuses, "serverHold")
		nd.Case.HoldAdded = true
		slices.Sort(nd.Statuses)
	}
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	r.casePollLocked("hold", nd, *nd.Case, ev.at)
}

// caseDeleteDueLocked deletes a domain at the deletion deadline, bypassing delete prohibitions. With quarantine
// on, the domain enters quarantine: the case-delete message is queued at the deadline and a quarantine purge
// message follows at quarantine end. Without it the domain is purged at once. Caller holds r.mu (write).
func (r *Registry) caseDeleteDueLocked(d *Domain, ev event, h *eventHeap, now time.Time) {
	if d.Case == nil || !d.Case.Delete.Equal(ev.at) {
		return
	}
	if d.Transfer != nil && d.Transfer.Status == TrPending {
		r.closeTransferLocked(d, TrServerCancelled, ev.at, MsgTransferCancelled)
		d = r.domains[ev.name]
	}
	r.casePollLocked("delete", d, *d.Case, ev.at)
	nd := cloneDomain(d)
	nd.Case = nil
	if r.quarantine > 0 {
		r.enterQuarantineLocked(nd, ev.at, true)
		if q := r.domains[ev.name]; q.Quarantine != nil && !now.Before(q.Quarantine.End) {
			pushEvent(h, event{q.Quarantine.End, evQuarantineEnd, ev.name})
		}
		return
	}
	nd.serverDelete = true
	r.purgeDomainLocked(nd)
}

// casePollLocked queues the message for one case step ("open", "hold", "delete", "close") to the domain's
// current sponsor. Case messages are always queued, whatever PollEvents selects. Caller holds r.mu (write).
func (r *Registry) casePollLocked(step string, d *Domain, c VerificationCase, at time.Time) {
	class := "verification_" + step
	var generic string
	switch step {
	case "open":
		generic = "Verification case opened for domain " + d.Name + ". serverHold at " + c.Deactivate.UTC().Format(time.RFC3339) +
			", deletion at " + c.Delete.UTC().Format(time.RFC3339) + "."
	case "hold":
		generic = "Domain " + d.Name + " placed on serverHold because the verification case is open. Deletion at " +
			c.Delete.UTC().Format(time.RFC3339) + "."
	case "close":
		generic = "Verification case for domain " + d.Name + " closed."
	default:
		generic = "Domain " + d.Name + " deleted because the verification case was not closed."
	}
	text := r.pollText(class, generic, map[string]string{
		"domain":       d.Name,
		"registrar":    d.ClID,
		"opened":       c.Opened.UTC().Format(time.RFC3339),
		"deactivation": c.Deactivate.UTC().Format(time.RFC3339),
		"deletion":     c.Delete.UTC().Format(time.RFC3339),
	})
	if d.ClID == "" {
		return
	}
	r.enqueueEvent(d.ClID, Message{Text: text, QDate: at},
		PollEventData{Class: class, Domain: d.Name, Deactivate: c.Deactivate, Delete: c.Delete}, at)
}

// caseOpen reports whether any domain has an open verification case, so Settle runs without lifecycle options.
// Caller holds r.mu.
func (r *Registry) caseOpen() bool {
	for _, d := range r.domains {
		if d.Case != nil {
			return true
		}
	}
	return false
}

// closeRegistrantCasesLocked closes the open case of every domain whose registrant is contact id (a success
// report on an admin or tech contact does not close a case). Caller holds r.mu (write).
func (r *Registry) closeRegistrantCasesLocked(id string, at time.Time) {
	names := make([]string, 0, len(r.contactRefs[id]))
	for n := range r.contactRefs[id] {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if d := r.domains[n]; d != nil && d.Case != nil && d.Registrant == id {
			r.closeCaseLocked(d, at)
		}
	}
}

// CaseView is the display state of an open verification case: Held once serverHold was placed, and the date of
// the next step (deactivation while pending, deletion once held).
type CaseView struct {
	Held       bool
	ActionDate time.Time
}

// ContactCaseView is the same state seen from the registrant contact of a domain with an open case.
type ContactCaseView CaseView

func caseView(d *Domain) *CaseView {
	if d.Case == nil {
		return nil
	}
	v := &CaseView{Held: d.Case.Held, ActionDate: d.Case.Deactivate}
	if d.Case.Held {
		v.ActionDate = d.Case.Delete
	}
	return v
}

// contactCase derives the case a registrant contact shows: the earliest action date over its domains with an
// open case, held when any of them is. Caller holds r.mu.
func (r *Registry) contactCase(id string) *ContactCaseView {
	var out *ContactCaseView
	for n := range r.contactRefs[id] {
		d := r.domains[n]
		if d == nil || d.Registrant != id {
			continue
		}
		v := caseView(d)
		if v == nil {
			continue
		}
		if out == nil {
			c := ContactCaseView(*v)
			out = &c
			continue
		}
		out.Held = out.Held || v.Held
		if v.ActionDate.Before(out.ActionDate) {
			out.ActionDate = v.ActionDate
		}
	}
	return out
}
