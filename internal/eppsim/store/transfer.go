package store

import (
	"slices"
	"time"
)

// Transfer record statuses (RFC 5731 §3.2.4 trStatus values).
const (
	TrPending         = "pending"
	TrClientApproved  = "clientApproved"
	TrServerApproved  = "serverApproved"
	TrClientRejected  = "clientRejected"
	TrClientCancelled = "clientCancelled"
	TrServerCancelled = "serverCancelled"
)

// TransferRecord is the pending or most recent transfer of a domain (D-13). Records are replaced, never mutated.
type TransferRecord struct {
	Status         string
	ReID, AcID     string    // requesting registrar; losing sponsor at request time
	ReDate, AcDate time.Time // AcDate: deadline while pending (ReDate when the window is 0); action time once closed
	Months         int       // validated transfer period
	ExDate         time.Time // projected exDate while pending; resulting exDate once closed
}

// Poll message texts (D-19).
const (
	MsgTransferRequested    = "Transfer requested."
	MsgTransferApproved     = "Transfer approved."
	MsgTransferAutoApproved = "Transfer auto-approved."
	MsgTransferRejected     = "Transfer rejected."
	MsgTransferCancelled    = "Transfer cancelled."
)

// DomainTransferReq is the input for TransferRequest. AuthInfo nil or "" is missing (2003).
type DomainTransferReq struct {
	Name               string
	AuthInfo           *string
	Period, PeriodUnit string // as sent; "" = 1 year (D-09)
}

// transferParties reports whether clID is the losing sponsor (approve/reject) and/or the requester (cancel) of rec.
// Shared by domain and contact transfers.
func transferParties(rec *TransferRecord, clID string) (isSponsor, isRequester bool) {
	return clID == rec.AcID, clID == rec.ReID
}

// transferStatusText maps a closing trStatus to its poll message text (D-19).
func transferStatusText(status string) string {
	switch status {
	case TrClientApproved:
		return MsgTransferApproved
	case TrServerApproved:
		return MsgTransferAutoApproved
	case TrClientRejected:
		return MsgTransferRejected
	case TrClientCancelled, TrServerCancelled:
		return MsgTransferCancelled
	}
	return MsgTransferRequested
}

// newTransferRecord builds a pending record. The deadline (AcDate) is at+window, or at when window is 0.
func newTransferRecord(reID, acID string, at time.Time, window time.Duration, exDate time.Time) *TransferRecord {
	acDate := at
	if window > 0 {
		acDate = at.Add(window)
	}
	return &TransferRecord{Status: TrPending, ReID: reID, AcID: acID, ReDate: at, AcDate: acDate, ExDate: exDate}
}

// transferDeadline is when a pending record auto-approves (ReDate + transfer window).
func (r *Registry) transferDeadline(rec *TransferRecord) time.Time {
	return rec.ReDate.Add(r.transferWindow)
}

func transferView(d *Domain) TransferView {
	t := d.Transfer
	return TransferView{
		Name: d.Name, Status: t.Status, ReID: t.ReID, AcID: t.AcID,
		ReDate: t.ReDate, AcDate: t.AcDate, ExDate: t.ExDate,
	}
}

// notifyTransferLocked enqueues a trnData message to the losing sponsor, then the requester. Caller holds r.mu.
func (r *Registry) notifyTransferLocked(d *Domain, text string, at time.Time) {
	v := transferView(d)
	if r.hasPollTemplate("domain_transfer") {
		text = r.pollText("domain_transfer", text, map[string]string{"name": d.Name, "date": ymd(at), "registrar": d.Transfer.ReID, "status": string(d.Transfer.Status)})
	}
	r.enqueueLocked(d.Transfer.AcID, Message{QDate: at, Text: text, Transfer: &v}, at)
	r.enqueueLocked(d.Transfer.ReID, Message{QDate: at, Text: text, Transfer: &v}, at)
}

// lookupPending finds the domain and checks a transfer is pending. Caller holds r.mu.
func (r *Registry) lookupPending(name string) (*Domain, error) {
	n, err := NormalizeName(name)
	if err != nil {
		return nil, err
	}
	d, ok := r.domains[n]
	if !ok {
		return nil, errf(KindNotFound, n, "domain does not exist")
	}
	if d.Transfer == nil || d.Transfer.Status != TrPending {
		return nil, errf(KindNotPending, n, "no transfer is pending for this domain")
	}
	return d, nil
}

// TransferRequest starts a transfer to clID (D-06..D-09). Check order is pinned by tests.
func (r *Registry) TransferRequest(clID string, in DomainTransferReq) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(in.Name)
	if err != nil {
		return TransferView{}, err
	}
	d, ok := r.domains[n]
	if !ok {
		return TransferView{}, errf(KindNotFound, n, "domain does not exist")
	}
	if d.ClID == clID {
		return TransferView{}, errf(KindNotEligible, n, "the requesting registrar already sponsors this domain")
	}
	if in.AuthInfo == nil || *in.AuthInfo == "" {
		return TransferView{}, errf(KindMissing, "domain:authInfo", "authInfo is required for a transfer request")
	}
	if *in.AuthInfo != d.AuthInfo {
		return TransferView{}, errf(KindAuthInfo, "domain:authInfo", "invalid authorization information")
	}
	if r.authInfoTTL > 0 && !now.Before(d.AuthInfoAt.Add(r.authInfoTTL)) {
		reason := r.authInfoTTLReason
		if reason == "" {
			reason = "authorization information has expired"
		}
		return TransferView{}, errf(KindAuthInfo, "domain:authInfo", reason)
	}
	if d.Transfer != nil && d.Transfer.Status == TrPending {
		return TransferView{}, errf(KindPendingTransfer, n, "a transfer is already pending for this domain")
	}
	if err := checkProhibited(d.Statuses, OpTransfer, nil); err != nil {
		return TransferView{}, err
	}
	if r.transferLock > 0 && now.Before(maxTime(d.CrDate, d.TrDate).Add(r.transferLock)) {
		return TransferView{}, errf(KindProhibited, n, "domain is within "+daysText(r.transferLock)+" of registration/transfer")
	}
	months, err := periodToMonths(in.Period, in.PeriodUnit)
	if err != nil {
		return TransferView{}, err
	}
	newEx := AddMonths(d.ExDate, months)
	if newEx.After(AddMonths(now, maxRegistrationMonths)) {
		return TransferView{}, errf(KindPolicy, "domain:period", "transfer would extend the registration beyond 10 years")
	}
	nd := cloneDomain(d)
	nd.Statuses = append(nd.Statuses, "pendingTransfer")
	slices.Sort(nd.Statuses)
	nd.Transfer = newTransferRecord(clID, d.ClID, now, r.transferWindow, newEx)
	nd.Transfer.Months = months
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	if r.transferImmediate {
		// D-14: no "requested" message; completeTransferLocked enqueues one approval message to each party.
		return r.completeTransferLocked(nd, TrServerApproved, now, MsgTransferAutoApproved), nil
	}
	r.scheduleNextTransfer()
	r.notifyTransferLocked(nd, MsgTransferRequested, now)
	return transferView(nd), nil
}

// TransferApprove lets the losing sponsor approve a pending transfer.
func (r *Registry) TransferApprove(clID, name string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	d, err := r.lookupPending(name)
	if err != nil {
		return TransferView{}, err
	}
	if isSponsor, _ := transferParties(d.Transfer, clID); !isSponsor {
		return TransferView{}, errf(KindNotSponsor, d.Name, "only the sponsoring registrar may approve or reject a transfer")
	}
	return r.completeTransferLocked(d, TrClientApproved, now, MsgTransferApproved), nil
}

// TransferReject lets the losing sponsor reject a pending transfer.
func (r *Registry) TransferReject(clID, name string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	d, err := r.lookupPending(name)
	if err != nil {
		return TransferView{}, err
	}
	if isSponsor, _ := transferParties(d.Transfer, clID); !isSponsor {
		return TransferView{}, errf(KindNotSponsor, d.Name, "only the sponsoring registrar may approve or reject a transfer")
	}
	return r.closeTransferLocked(d, TrClientRejected, now, MsgTransferRejected), nil
}

// TransferCancel lets the requester cancel a pending transfer.
func (r *Registry) TransferCancel(clID, name string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	d, err := r.lookupPending(name)
	if err != nil {
		return TransferView{}, err
	}
	if _, isRequester := transferParties(d.Transfer, clID); !isRequester {
		return TransferView{}, errf(KindNotSponsor, d.Name, "only the requesting registrar may cancel a transfer")
	}
	return r.closeTransferLocked(d, TrClientCancelled, now, MsgTransferCancelled), nil
}

// TransferQuery returns the pending or last transfer to either party (D-13); authInfo is not consulted.
func (r *Registry) TransferQuery(clID, name string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return TransferView{}, err
	}
	d, ok := r.domains[n]
	if !ok {
		return TransferView{}, errf(KindNotFound, n, "domain does not exist")
	}
	if d.Transfer == nil {
		return TransferView{}, errf(KindNotPending, n, "domain has no transfer record")
	}
	if isSponsor, isRequester := transferParties(d.Transfer, clID); !isSponsor && !isRequester {
		return TransferView{}, errf(KindNotSponsor, n, "only the parties to the transfer may query it")
	}
	return transferView(d), nil
}

// completeTransferLocked applies a transfer to the requester (D-14); shared with auto-approval. Caller holds r.mu.
func (r *Registry) completeTransferLocked(d *Domain, status string, at time.Time, text string) TransferView {
	rec := *d.Transfer
	nd := cloneDomain(d)
	nd.ClID = rec.ReID
	nd.ExDate = AddMonths(d.ExDate, rec.Months)
	nd.TrDate = at
	nd.AuthInfo = r.newAuthInfo()
	nd.AuthInfoAt = at
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "pendingTransfer" })
	rec.Status, rec.AcDate, rec.ExDate = status, at, nd.ExDate
	nd.Transfer = &rec
	r.openGrace(nd, RGPTransferPeriod, at)
	for _, hn := range r.subordinateHosts(d.Name) {
		r.hosts[hn].ClID = rec.ReID
	}
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	r.scheduleNextTransfer()
	r.notifyTransferLocked(nd, text, at)
	return transferView(nd)
}

// closeTransferLocked ends a pending transfer without changing sponsor (D-15). Caller holds r.mu.
func (r *Registry) closeTransferLocked(d *Domain, status string, at time.Time, text string) TransferView {
	rec := *d.Transfer
	nd := cloneDomain(d)
	nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "pendingTransfer" })
	rec.Status, rec.AcDate, rec.ExDate = status, at, d.ExDate
	nd.Transfer = &rec
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	r.scheduleNextTransfer()
	r.notifyTransferLocked(nd, text, at)
	return transferView(nd)
}

// scheduleNextTransfer recomputes r.nextTransfer from all pending domain and contact transfers. Caller holds r.mu.
func (r *Registry) scheduleNextTransfer() {
	r.nextTransfer = time.Time{}
	if r.transferWindow <= 0 {
		return
	}
	note := func(at time.Time) {
		if r.nextTransfer.IsZero() || at.Before(r.nextTransfer) {
			r.nextTransfer = at
		}
	}
	for _, d := range r.domains {
		if d.Transfer != nil && d.Transfer.Status == TrPending {
			note(r.transferDeadline(d.Transfer))
		}
	}
	// Pending contact transfers share the marker so expireLocked wakes for them.
	for _, c := range r.contacts {
		if c.Transfer != nil && c.Transfer.Status == TrPending {
			note(r.transferDeadline(c.Transfer))
		}
	}
}
