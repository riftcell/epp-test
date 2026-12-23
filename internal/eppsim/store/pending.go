package store

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// PendingOps is a bitmask of the commands that become pending actions awaiting registry approval (Phase 31 D-18).
// Zero = none (the default).
type PendingOps uint8

// Pending action kinds selectable with --pending-actions.
const (
	PendingCreate PendingOps = 1 << iota
	PendingRenew
	PendingTransfer
	PendingUpdate

	PendingAll = PendingCreate | PendingRenew | PendingTransfer | PendingUpdate
)

// Has reports whether every bit of c is set (and c is non-zero).
func (p PendingOps) Has(c PendingOps) bool { return c != 0 && p&c == c }

// ParsePendingActions parses a comma list of create, renew, transfer, update or all. "" = 0.
func ParsePendingActions(s string) (PendingOps, error) {
	var out PendingOps
	if strings.TrimSpace(s) == "" {
		return 0, nil
	}
	for _, w := range strings.Split(s, ",") {
		w = strings.ToLower(strings.TrimSpace(w))
		switch w {
		case "create":
			out |= PendingCreate
		case "renew":
			out |= PendingRenew
		case "transfer":
			out |= PendingTransfer
		case "update":
			out |= PendingUpdate
		case "all":
			out |= PendingAll
		default:
			return 0, fmt.Errorf("unknown pending action %q (want create, renew, transfer, update or all)", w)
		}
	}
	return out, nil
}

// Pending action kinds (PendingAction.Kind).
const (
	PendingKindCreate   = "create"
	PendingKindRenew    = "renew"
	PendingKindUpdate   = "update"
	PendingKindTransfer = "transfer"
)

// TRID carries the client and server transaction ids of the command that started a pending action. The store
// allocates nothing; handlers pass them so approval can echo them in domain:panData (Phase 31 D-22).
type TRID struct{ Cl, Sv string }

// PendingAction is one deferred domain command awaiting registry approval; at most one per domain (D-21).
// Requester is the registrar that sent the command and receives the panData message.
type PendingAction struct {
	Domain, Kind, Requester, ClTRID, SvTRID string
	At                                      time.Time
	RenewExpiry                             time.Time          // renew: the exDate applied on approval
	Months                                  int                // transfer: the validated transfer period
	Update                                  *DomainUpdate      // update: the change applied on approval (cloned)
	Transfer                                *DomainTransferReq // transfer: the request (cloned); behaviour arrives with the transfer gate
}

func clonePending(p *PendingAction) *PendingAction {
	c := *p
	c.Update = cloneDomainUpdate(p.Update)
	if p.Transfer != nil {
		t := *p.Transfer
		if t.AuthInfo != nil {
			a := *t.AuthInfo
			t.AuthInfo = &a
		}
		t.Ext = p.Transfer.Ext.clone()
		c.Transfer = &t
	}
	return &c
}

// cloneDomainUpdate deep-copies u; nil stays nil.
func cloneDomainUpdate(u *DomainUpdate) *DomainUpdate {
	if u == nil {
		return nil
	}
	c := *u
	c.AddNS, c.RemNS = slices.Clone(u.AddNS), slices.Clone(u.RemNS)
	c.AddAttr, c.RemAttr = slices.Clone(u.AddAttr), slices.Clone(u.RemAttr)
	c.AddContacts, c.RemContacts = slices.Clone(u.AddContacts), slices.Clone(u.RemContacts)
	c.AddStatus, c.RemStatus = slices.Clone(u.AddStatus), slices.Clone(u.RemStatus)
	if u.Registrant != nil {
		v := *u.Registrant
		c.Registrant = &v
	}
	if u.AuthInfo != nil {
		v := *u.AuthInfo
		c.AuthInfo = &v
	}
	if u.SecDNS != nil {
		sc := *u.SecDNS
		sc.Add, sc.Rem = slices.Clone(u.SecDNS.Add), slices.Clone(u.SecDNS.Rem)
		if u.SecDNS.MaxSigLife != nil {
			v := *u.SecDNS.MaxSigLife
			sc.MaxSigLife = &v
		}
		c.SecDNS = &sc
	}
	return &c
}

// pendingStatus is the stored domain status that marks kind.
func pendingStatus(kind string) string {
	switch kind {
	case PendingKindCreate:
		return "pendingCreate"
	case PendingKindRenew:
		return "pendingRenew"
	case PendingKindUpdate:
		return "pendingUpdate"
	}
	return "pendingTransfer"
}

// requestPendingLocked records act for d (the command already passed validation), marks the domain with the
// matching pending status and returns its view with Pending set. Caller holds r.mu (write).
func (r *Registry) requestPendingLocked(d *Domain, act *PendingAction, requester string, trid TRID, now time.Time) DomainView {
	act.Domain, act.Requester, act.ClTRID, act.SvTRID, act.At = d.Name, requester, trid.Cl, trid.Sv, now
	nd := cloneDomain(d)
	nd.Statuses = append(nd.Statuses, pendingStatus(act.Kind))
	slices.Sort(nd.Statuses)
	r.domains[nd.Name] = nd
	r.pendingActions[nd.Name] = act
	v := r.view(nd)
	v.Pending = true
	return v
}

// contactPendingRef reports whether a pending update would reference the contact (added contacts or registrant).
func (r *Registry) contactPendingRef(id string) bool {
	for _, p := range r.pendingActions {
		u := p.Update
		if u == nil {
			continue
		}
		if u.Registrant != nil && *u.Registrant == id {
			return true
		}
		for _, c := range u.AddContacts {
			if c.ID == id {
				return true
			}
		}
	}
	return false
}

// PendingActions returns the pending actions sorted by domain (copies).
func (r *Registry) PendingActions() []PendingAction {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.pendingListLocked()
}

func (r *Registry) pendingListLocked() []PendingAction {
	var out []PendingAction
	for _, name := range slices.Sorted(maps.Keys(r.pendingActions)) {
		out = append(out, *clonePending(r.pendingActions[name]))
	}
	return out
}

// ApprovePending commits the pending action of a domain and queues domain:panData (result 1) to the requester.
func (r *Registry) ApprovePending(domain string) error { return r.resolvePending(domain, true) }

// DenyPending drops the pending action of a domain and queues domain:panData (result 0) to the requester.
func (r *Registry) DenyPending(domain string) error { return r.resolvePending(domain, false) }

func (r *Registry) resolvePending(domain string, approve bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	name, err := NormalizeName(domain)
	if err != nil {
		return err
	}
	act, ok := r.pendingActions[name]
	if !ok {
		return errf(KindNotFound, name, "no pending action")
	}
	d, ok := r.domains[name]
	if !ok {
		delete(r.pendingActions, name)
		return errf(KindNotFound, name, "domain no longer exists")
	}
	switch act.Kind {
	case PendingKindTransfer:
		if approve {
			err = r.approveTransferLocked(act, d, now)
		} else {
			err = r.denyTransferLocked(act, d, now)
		}
	default:
		err = r.finishPendingLocked(act, d, approve, now)
	}
	if err != nil {
		return err
	}
	delete(r.pendingActions, name)
	r.panPendingLocked(act, approve, now)
	return nil
}

// approveTransferLocked turns a gated transfer request into the normal pending TransferRecord, with ReDate at
// approval time so the window counts from approval, and continues exactly as TransferRequest does.
func (r *Registry) approveTransferLocked(act *PendingAction, d *Domain, now time.Time) error {
	nd := cloneDomain(d)
	nd.Transfer = newTransferRecord(act.Requester, d.ClID, now, r.transferWindow, AddMonths(d.ExDate, act.Months))
	nd.Transfer.Months = act.Months
	if act.Transfer != nil {
		nd.Transfer.Ext = act.Transfer.Ext.clone()
	}
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	r.startTransferLocked(nd, now)
	return nil
}

// denyTransferLocked drops the gate: pendingTransfer is removed and the transfer state is left as it was.
func (r *Registry) denyTransferLocked(_ *PendingAction, d *Domain, _ time.Time) error {
	nd := cloneDomain(d)
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "pendingTransfer" })
	r.commitDomainLocked(d, nd)
	return nil
}

// finishPendingLocked commits or drops a create, renew or update action. Caller holds r.mu (write).
func (r *Registry) finishPendingLocked(act *PendingAction, d *Domain, approve bool, now time.Time) error {
	status := pendingStatus(act.Kind)
	if !approve && act.Kind == PendingKindCreate {
		r.purgeDomainLocked(d)
		return nil
	}
	var nd *Domain
	if approve && act.Kind == PendingKindUpdate {
		var err error
		if nd, err = r.planUpdateLocked(act.Requester, d, *act.Update, now, false); err != nil {
			return err
		}
	} else {
		nd = cloneDomain(d)
	}
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == status })
	if approve {
		switch act.Kind {
		case PendingKindCreate:
			r.openGrace(nd, RGPAddPeriod, now)
		case PendingKindRenew:
			nd.ExDate = act.RenewExpiry
			nd.UpID, nd.UpDate = act.Requester, now
			r.openGrace(nd, RGPRenewPeriod, now)
		}
	}
	r.commitDomainLocked(d, nd)
	return nil
}

// panPendingLocked queues the domain:panData result for act to its requester, whatever --poll-events says (D-19).
func (r *Registry) panPendingLocked(act *PendingAction, approve bool, now time.Time) {
	result := "denied"
	if approve {
		result = "approved"
	}
	text := "Pending " + act.Kind + " for domain " + act.Domain + ": " + result + "."
	if r.hasPollTemplate("pending_action") {
		text = r.pollText("pending_action", text, map[string]string{
			"name": act.Domain, "date": ymd(now), "registrar": act.Requester, "action": act.Kind, "result": result,
		})
	}
	pv := &PanView{Name: act.Domain, Result: approve, Date: now, ClTRID: act.ClTRID, SvTRID: act.SvTRID}
	r.enqueueEvent(act.Requester, Message{Text: text, Pan: pv, QDate: now}, PollEventData{Class: "pending_action", Domain: act.Domain}, now)
}

// PendingEnabled reports whether op is configured as a pending action.
func (r *Registry) PendingEnabled(op PendingOps) bool { return r.pending.Has(op) }
