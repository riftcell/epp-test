package store

import (
	"slices"
	"time"
)

// Contact transfer (RFC 5733 §3.2.4), opt-in via Options.ContactTransfer. It reuses the domain transfer record and
// helpers (transferParties, newTransferRecord, transferDeadline, transferStatusText). Completion changes the sponsor
// and resets authInfo but does not touch UpDate or the domains that reference the contact (D-05). transferImmediate
// (nicat) does not apply to contacts. Contact transfer messages are always on, like domain transfers (D-13).

func contactTransferView(c *Contact) TransferView {
	t := c.Transfer
	return TransferView{Name: c.ID, Status: t.Status, ReID: t.ReID, AcID: t.AcID, ReDate: t.ReDate, AcDate: t.AcDate, Contact: true}
}

// notifyContactTransferLocked enqueues the trnData message to the losing sponsor, then the requester. Caller holds r.mu.
func (r *Registry) notifyContactTransferLocked(c *Contact, text string, at time.Time) {
	v := contactTransferView(c)
	if r.hasPollTemplate("contact_transfer") {
		text = r.pollText("contact_transfer", text, map[string]string{"name": c.ID, "date": ymd(at), "registrar": c.Transfer.ReID, "status": string(c.Transfer.Status)})
	}
	ev := PollEventData{Class: "contact_transfer", Domain: c.ID, Transfer: &v}
	r.enqueueEvent(c.Transfer.AcID, Message{QDate: at, Text: text, Transfer: &v}, ev, at)
	r.enqueueEvent(c.Transfer.ReID, Message{QDate: at, Text: text, Transfer: &v}, ev, at)
}

// contactPendingLocked finds the contact and checks a transfer is pending. Caller holds r.mu.
func (r *Registry) contactPendingLocked(id string) (*Contact, error) {
	if !r.contactTransfer {
		return nil, errf(KindUnimplemented, "contact:transfer", "contact transfer is not enabled")
	}
	c, ok := r.contacts[id]
	if !ok {
		return nil, errf(KindNotFound, id, "contact does not exist")
	}
	if c.Transfer == nil || c.Transfer.Status != TrPending {
		return nil, errf(KindNotPending, id, "no transfer is pending for this contact")
	}
	return c, nil
}

// ContactTransferRequest starts a transfer of contact id to clID.
func (r *Registry) ContactTransferRequest(clID, id, authInfo string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if !r.contactTransfer {
		return TransferView{}, errf(KindUnimplemented, "contact:transfer", "contact transfer is not enabled")
	}
	c, ok := r.contacts[id]
	if !ok {
		return TransferView{}, errf(KindNotFound, id, "contact does not exist")
	}
	if c.ClID == clID {
		return TransferView{}, errf(KindNotEligible, id, "the requesting registrar already sponsors this contact")
	}
	if c.AuthInfo == "" {
		return TransferView{}, errf(KindAuthInfo, "contact:authInfo", "invalid authorization information")
	}
	if authInfo == "" {
		return TransferView{}, errf(KindMissing, "contact:authInfo", "authInfo is required for a transfer request")
	}
	if authInfo != c.AuthInfo {
		return TransferView{}, errf(KindAuthInfo, "contact:authInfo", "invalid authorization information")
	}
	if c.Transfer != nil && c.Transfer.Status == TrPending {
		return TransferView{}, errf(KindPendingTransfer, id, "a transfer is already pending for this contact")
	}
	if err := checkProhibited(c.Statuses, OpTransfer, nil); err != nil {
		return TransferView{}, err
	}
	nc := cloneContact(c)
	nc.Statuses = append(nc.Statuses, "pendingTransfer")
	slices.Sort(nc.Statuses)
	nc.Transfer = newTransferRecord(clID, c.ClID, now, r.transferWindow, time.Time{})
	r.contacts[id] = &nc
	r.scheduleNextTransfer()
	r.setNextEvent()
	r.notifyContactTransferLocked(&nc, MsgTransferRequested, now)
	return contactTransferView(&nc), nil
}

// ContactTransferApprove lets the losing sponsor approve a pending transfer.
func (r *Registry) ContactTransferApprove(clID, id string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	c, err := r.contactPendingLocked(id)
	if err != nil {
		return TransferView{}, err
	}
	if isSponsor, _ := transferParties(c.Transfer, clID); !isSponsor {
		return TransferView{}, errf(KindNotSponsor, id, "only the sponsoring registrar may approve or reject a transfer")
	}
	return r.completeContactTransferLocked(c, TrClientApproved, now, transferStatusText(TrClientApproved)), nil
}

// ContactTransferReject lets the losing sponsor reject a pending transfer.
func (r *Registry) ContactTransferReject(clID, id string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	c, err := r.contactPendingLocked(id)
	if err != nil {
		return TransferView{}, err
	}
	if isSponsor, _ := transferParties(c.Transfer, clID); !isSponsor {
		return TransferView{}, errf(KindNotSponsor, id, "only the sponsoring registrar may approve or reject a transfer")
	}
	return r.closeContactTransferLocked(c, TrClientRejected, now, transferStatusText(TrClientRejected)), nil
}

// ContactTransferCancel lets the requester cancel a pending transfer.
func (r *Registry) ContactTransferCancel(clID, id string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	c, err := r.contactPendingLocked(id)
	if err != nil {
		return TransferView{}, err
	}
	if _, isRequester := transferParties(c.Transfer, clID); !isRequester {
		return TransferView{}, errf(KindNotSponsor, id, "only the requesting registrar may cancel a transfer")
	}
	return r.closeContactTransferLocked(c, TrClientCancelled, now, transferStatusText(TrClientCancelled)), nil
}

// ContactTransferQuery returns the pending or last transfer to either party; authInfo is not consulted.
func (r *Registry) ContactTransferQuery(clID, id string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if !r.contactTransfer {
		return TransferView{}, errf(KindUnimplemented, "contact:transfer", "contact transfer is not enabled")
	}
	c, ok := r.contacts[id]
	if !ok {
		return TransferView{}, errf(KindNotFound, id, "contact does not exist")
	}
	if c.Transfer == nil {
		return TransferView{}, errf(KindNotPending, id, "contact has no transfer record")
	}
	if isSponsor, isRequester := transferParties(c.Transfer, clID); !isSponsor && !isRequester {
		return TransferView{}, errf(KindNotSponsor, id, "only the parties to the transfer may query it")
	}
	return contactTransferView(c), nil
}

// completeContactTransferLocked hands the contact to the requester. Caller holds r.mu.
func (r *Registry) completeContactTransferLocked(c *Contact, status string, at time.Time, text string) TransferView {
	rec := *c.Transfer
	nc := cloneContact(c)
	nc.ClID = rec.ReID
	nc.TrDate = at
	nc.AuthInfo = r.newAuthInfo()
	nc.Statuses = slices.DeleteFunc(nc.Statuses, func(s string) bool { return s == "pendingTransfer" })
	rec.Status, rec.AcDate = status, at
	nc.Transfer = &rec
	r.contacts[nc.ID] = &nc
	r.scheduleNextTransfer()
	r.setNextEvent()
	r.notifyContactTransferLocked(&nc, text, at)
	return contactTransferView(&nc)
}

// closeContactTransferLocked ends a pending transfer without changing sponsor. Caller holds r.mu.
func (r *Registry) closeContactTransferLocked(c *Contact, status string, at time.Time, text string) TransferView {
	rec := *c.Transfer
	nc := cloneContact(c)
	nc.Statuses = slices.DeleteFunc(nc.Statuses, func(s string) bool { return s == "pendingTransfer" })
	rec.Status, rec.AcDate = status, at
	nc.Transfer = &rec
	r.contacts[nc.ID] = &nc
	r.scheduleNextTransfer()
	r.setNextEvent()
	r.notifyContactTransferLocked(&nc, text, at)
	return contactTransferView(&nc)
}

// contactTransferDueLocked auto-approves a due contact transfer at its deadline. Stale events are dropped.
func (r *Registry) contactTransferDueLocked(ev event) {
	c, ok := r.contacts[ev.name]
	if !ok || c.Transfer == nil || c.Transfer.Status != TrPending || !r.transferDeadline(c.Transfer).Equal(ev.at) {
		return
	}
	r.completeContactTransferLocked(c, TrServerApproved, ev.at, transferStatusText(TrServerApproved))
}
