package store

import (
	"fmt"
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
	ReID, AcID     string       // requesting registrar; losing sponsor at request time
	ReDate, AcDate time.Time    // AcDate: deadline while pending (ReDate when the window is 0); action time once closed
	Months         int          // validated transfer period
	ExDate         time.Time    // projected exDate while pending; resulting exDate once closed
	Ext            *TransferExt // vendor transfer payload (internetx domaintransfer); nil when none
	NackReason     int          // vendor reject reason (internetx nackReason); 0 = none
}

// TransferExt is the vendor payload of a transfer request: values applied to the domain for the gaining registrar when
// the transfer completes. Parts that cannot be applied then are skipped. NSEntry is stored and shown only.
type TransferExt struct {
	NS         []string        // hostObj names as sent
	NSAttr     []HostAttrInput // hostAttr nameservers as sent (applied only with the hostAttr option)
	Registrant string          // "" = none
	Contacts   []DomainContact // as sent
	NSEntry    []string        // stored, no effect on the domain
}

func (e *TransferExt) clone() *TransferExt {
	if e == nil {
		return nil
	}
	c := *e
	c.NS = slices.Clone(e.NS)
	c.Contacts = slices.Clone(e.Contacts)
	c.NSEntry = slices.Clone(e.NSEntry)
	if e.NSAttr != nil {
		c.NSAttr = make([]HostAttrInput, len(e.NSAttr))
		for i, a := range e.NSAttr {
			c.NSAttr[i] = HostAttrInput{Name: a.Name, Addrs: slices.Clone(a.Addrs)}
		}
	}
	return &c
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
	Period, PeriodUnit string       // as sent; "" = 1 year (D-09)
	TRID               TRID         // client and server transaction ids, stored when the request becomes a pending action
	Ext                *TransferExt // vendor payload, nil when none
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
	ev := PollEventData{Class: "domain_transfer", Domain: d.Name, Transfer: &v}
	r.enqueueEvent(d.Transfer.AcID, Message{QDate: at, Text: text, Transfer: &v}, ev, at)
	r.enqueueEvent(d.Transfer.ReID, Message{QDate: at, Text: text, Transfer: &v}, ev, at)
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
	if err := r.transferGateLocked(n); err != nil {
		return TransferView{}, err
	}
	if r.scheduledDeleteLocks && !d.DelDate.IsZero() {
		return TransferView{}, errf(KindProhibited, n, "domain has a scheduled delete")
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
	in.Ext = in.Ext.clone() // the caller's payload is never shared with stored state
	if r.pending.Has(PendingTransfer) {
		// D-20: the gate runs after every check; no TransferRecord exists until the registry approves.
		r.requestPendingLocked(d, &PendingAction{Kind: PendingKindTransfer, Months: months, Transfer: &in}, clID, in.TRID, now)
		return TransferView{Name: n, Status: TrPending, ReID: clID, AcID: d.ClID, ReDate: now, AcDate: now, ExDate: newEx}, nil
	}
	nd := cloneDomain(d)
	nd.Statuses = append(nd.Statuses, "pendingTransfer")
	slices.Sort(nd.Statuses)
	nd.Transfer = newTransferRecord(clID, d.ClID, now, r.transferWindow, newEx)
	nd.Transfer.Months = months
	nd.Transfer.Ext = in.Ext.clone()
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	return r.startTransferLocked(nd, now), nil
}

// startTransferLocked runs a freshly stored pending record: completes it at once under transferImmediate (D-14, no
// "requested" message; completeTransferLocked enqueues one approval message to each party), else schedules the
// window and notifies both parties. Shared by TransferRequest and gate approval. Caller holds r.mu.
func (r *Registry) startTransferLocked(nd *Domain, now time.Time) TransferView {
	if r.transferImmediate {
		return r.completeTransferLocked(nd, TrServerApproved, now, MsgTransferAutoApproved)
	}
	r.scheduleNextTransfer()
	r.notifyTransferLocked(nd, MsgTransferRequested, now)
	return transferView(nd)
}

// transferGateLocked returns 2304 while the domain's transfer awaits registry approval (D-21). Caller holds r.mu.
func (r *Registry) transferGateLocked(name string) error {
	if a, ok := r.pendingActions[name]; ok && a.Kind == PendingKindTransfer {
		return errf(KindProhibited, "pendingTransfer", "transfer awaits registry approval")
	}
	return nil
}

// transferGateByNameLocked is transferGateLocked for a not yet normalized name.
func (r *Registry) transferGateByNameLocked(name string) error {
	n, err := NormalizeName(name)
	if err != nil {
		return err
	}
	return r.transferGateLocked(n)
}

// TransferApprove lets the losing sponsor approve a pending transfer.
func (r *Registry) TransferApprove(clID, name string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if err := r.transferGateByNameLocked(name); err != nil {
		return TransferView{}, err
	}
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
	return r.TransferRejectReason(clID, name, 0)
}

// TransferRejectReason is TransferReject with a vendor reject reason; 0 = none. A nonzero reason is recorded on the
// closed record and appended to the default poll text.
func (r *Registry) TransferRejectReason(clID, name string, nack int) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if err := r.transferGateByNameLocked(name); err != nil {
		return TransferView{}, err
	}
	d, err := r.lookupPending(name)
	if err != nil {
		return TransferView{}, err
	}
	if isSponsor, _ := transferParties(d.Transfer, clID); !isSponsor {
		return TransferView{}, errf(KindNotSponsor, d.Name, "only the sponsoring registrar may approve or reject a transfer")
	}
	text := MsgTransferRejected
	if nack != 0 {
		text += fmt.Sprintf(" (nackReason %d)", nack)
	}
	return r.closeTransferNackLocked(d, TrClientRejected, now, text, nack), nil
}

// TransferCancel lets the requester cancel a pending transfer.
func (r *Registry) TransferCancel(clID, name string) (TransferView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if err := r.transferGateByNameLocked(name); err != nil {
		return TransferView{}, err
	}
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
	if a, ok := r.pendingActions[n]; ok && a.Kind == PendingKindTransfer {
		if clID != a.Requester && clID != d.ClID {
			return TransferView{}, errf(KindNotSponsor, n, "only the parties to the transfer may query it")
		}
		return TransferView{Name: n, Status: TrPending, ReID: a.Requester, AcID: d.ClID, ReDate: a.At, AcDate: a.At, ExDate: AddMonths(d.ExDate, a.Months)}, nil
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
	if rec.Ext != nil {
		r.applyTransferExtLocked(nd, &rec)
	}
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
	return r.closeTransferNackLocked(d, status, at, text, 0)
}

func (r *Registry) closeTransferNackLocked(d *Domain, status string, at time.Time, text string, nack int) TransferView {
	rec := *d.Transfer
	rec.NackReason = nack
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

// applyTransferExtLocked applies the transfer payload to nd for the gaining registrar rec.ReID. Each part is
// independent; a part that cannot be applied (missing or foreign object, bad count) is skipped and the transfer still
// completes. Caller holds r.mu.
func (r *Registry) applyTransferExtLocked(nd *Domain, rec *TransferRecord) {
	e := rec.Ext
	if e.Registrant != "" {
		if c, ok := r.contacts[e.Registrant]; ok && c.ClID == rec.ReID {
			nd.Registrant = e.Registrant
		}
	}
	if len(e.Contacts) > 0 {
		ok := true
		for _, dc := range e.Contacts {
			if c, found := r.contacts[dc.ID]; !found || c.ClID != rec.ReID {
				ok = false
				break
			}
		}
		if ok {
			cs := slices.Clone(e.Contacts)
			sortContacts(cs)
			nd.Contacts = slices.Compact(cs)
		}
	}
	switch {
	case len(e.NS) > 0 && len(e.NSAttr) == 0:
		ns := make([]*Host, 0, len(e.NS))
		seen := map[string]bool{}
		for _, raw := range e.NS {
			n, err := NormalizeName(raw)
			h, found := r.hosts[n]
			if err != nil || seen[n] || !found || h.ClID != rec.ReID {
				return
			}
			seen[n] = true
			ns = append(ns, h)
		}
		if nsCountOK(len(ns)) {
			nd.NS, nd.NSAttr = ns, nil
		}
	case len(e.NSAttr) > 0 && len(e.NS) == 0 && r.hostAttr:
		attrs, err := normHostAttrs(e.NSAttr)
		if err != nil || attrGlue(nd.Name, attrs) != nil || !nsCountOK(len(attrs)) {
			return
		}
		nd.NS, nd.NSAttr = nil, attrs
	}
}
