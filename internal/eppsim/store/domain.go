package store

import (
	"fmt"
	"slices"
	"strings"
)

// DomainCreate is the input for CreateDomain.
type DomainCreate struct {
	Name       string          // as sent
	Period     string          // chardata as sent; "" = 12 months
	PeriodUnit string          // "y" or "m"; "" = "y"
	AuthInfo   string          // "" = generate (D-11)
	Registrant string          // contact ID; "" = missing (2003, D-08)
	Contacts   []DomainContact // as sent
	NS         []string        // hostObj names as sent
	HostAttr   bool            // any hostAttr present (2102, D-09)
	DS         []DSInput       // secDNS dsData as sent
	MaxSigLife *string         // secDNS maxSigLife as sent; nil = absent
	KeyData    bool            // any keyData present (2102, D-13)
}

// CheckResult is one domain:cd entry.
type CheckResult struct {
	Name   string // echoed as sent
	Avail  bool
	Reason string
}

// nsCountOK reports whether n is an allowed nameserver count: 0 or 2 to 13.
func nsCountOK(n int) bool { return n == 0 || (n >= 2 && n <= 13) }

// CreateDomain stores a domain with its references. Check order (tests rely on it): name blank, name syntax,
// period, registrant present, contact types and duplicates, hostAttr, keyData, NS syntax and duplicates, NS count,
// DS records and maxSigLife, name exists, registrant/contact existence, NS existence, object limit.
func (r *Registry) CreateDomain(clID string, in DomainCreate) (DomainView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if strings.TrimSpace(in.Name) == "" {
		return DomainView{}, errf(KindMissing, "domain:name", "domain name is required")
	}
	name, err := NormalizeName(in.Name)
	if err != nil {
		return DomainView{}, err
	}
	months, err := periodToMonths(in.Period, in.PeriodUnit)
	if err != nil {
		return DomainView{}, err
	}
	if strings.TrimSpace(in.Registrant) == "" {
		return DomainView{}, errf(KindMissing, "domain:registrant", "registrant is required")
	}
	seenC := map[DomainContact]bool{}
	for _, c := range in.Contacts {
		if c.Type != "admin" && c.Type != "billing" && c.Type != "tech" {
			return DomainView{}, errf(KindSyntax, c.Type, "contact type must be admin, billing or tech")
		}
		if seenC[c] {
			return DomainView{}, errf(KindPolicy, c.ID, "duplicate contact")
		}
		seenC[c] = true
	}
	if in.HostAttr {
		return DomainView{}, errf(KindUnimplemented, "domain:hostAttr", "hostAttr is not supported; create the host and use hostObj")
	}
	if in.KeyData {
		return DomainView{}, errf(KindUnimplemented, "secDNS:keyData", "the keyData interface is not supported; send dsData")
	}
	nsNames := make([]string, 0, len(in.NS))
	seenN := map[string]bool{}
	for _, raw := range in.NS {
		n, err := NormalizeName(raw)
		if err != nil {
			return DomainView{}, err
		}
		if seenN[n] {
			return DomainView{}, errf(KindPolicy, n, "duplicate nameserver")
		}
		seenN[n] = true
		nsNames = append(nsNames, n)
	}
	if !nsCountOK(len(nsNames)) {
		return DomainView{}, errf(KindPolicy, "domain:ns", "a domain needs 0 or 2 to 13 nameservers")
	}
	ds := make([]DSRecord, 0, len(in.DS))
	for _, raw := range in.DS {
		rec, err := ParseDS(raw)
		if err != nil {
			return DomainView{}, err
		}
		if slices.Contains(ds, rec) {
			return DomainView{}, errf(KindPolicy, dsLabel(rec), "duplicate DS record")
		}
		ds = append(ds, rec)
	}
	if r.maxDS > 0 && len(ds) > r.maxDS {
		return DomainView{}, errf(KindPolicy, "secDNS:dsData", fmt.Sprintf("at most %d DS records per domain (max-ds-records)", r.maxDS))
	}
	msl := 0
	if in.MaxSigLife != nil {
		if msl, err = parseMaxSigLife(*in.MaxSigLife); err != nil {
			return DomainView{}, err
		}
		if len(ds) == 0 {
			return DomainView{}, errf(KindPolicy, "secDNS:maxSigLife", "maxSigLife needs at least one DS record")
		}
	}
	if _, ok := r.domains[name]; ok {
		return DomainView{}, errf(KindExists, name, "domain already exists")
	}
	if _, ok := r.contacts[in.Registrant]; !ok {
		return DomainView{}, errf(KindNotFound, in.Registrant, "contact "+in.Registrant+" does not exist")
	}
	for _, c := range in.Contacts {
		if _, ok := r.contacts[c.ID]; !ok {
			return DomainView{}, errf(KindNotFound, c.ID, "contact "+c.ID+" does not exist")
		}
	}
	ns := make([]*Host, 0, len(nsNames))
	for _, n := range nsNames {
		h, ok := r.hosts[n]
		if !ok {
			return DomainView{}, errf(KindNotFound, n, "host "+n+" does not exist")
		}
		ns = append(ns, h)
	}
	if err := r.checkLimit(); err != nil {
		return DomainView{}, err
	}
	r.nextDomain++
	contacts := slices.Clone(in.Contacts)
	sortContacts(contacts)
	d := &Domain{
		Name: name, ROID: fmt.Sprintf("%d-MOCK", r.nextDomain), ClID: clID, CrID: clID,
		CrDate: now, ExDate: AddMonths(now, months), AuthInfo: in.AuthInfo, AuthInfoAt: now,
		Registrant: in.Registrant, Contacts: contacts, NS: ns, DS: nilIfEmpty(ds), MaxSigLife: msl,
	}
	if d.AuthInfo == "" {
		d.AuthInfo = r.newAuthInfo()
	}
	r.openGrace(d, RGPAddPeriod, now)
	r.domains[name] = d
	r.linkDomain(d)
	return r.view(d), nil
}

// InfoDomain returns a domain view. hosts is the RFC 5731 info attribute: "" or "all" (ns + subordinate hosts),
// "del" (ns only), "sub" (hosts only), "none". The bool reports whether AuthInfo is filled: always for the
// sponsor; for others only with the correct authInfo (wrong -> KindAuthInfo, OBJ-07).
func (r *Registry) InfoDomain(clID, name string, authInfo *string, hosts string) (DomainView, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return DomainView{}, false, err
	}
	if hosts != "" && hosts != "all" && hosts != "del" && hosts != "sub" && hosts != "none" {
		return DomainView{}, false, errf(KindSyntax, hosts, "hosts must be all, del, sub or none")
	}
	d, ok := r.domains[n]
	if !ok {
		return DomainView{}, false, errf(KindNotFound, n, "domain does not exist")
	}
	v := r.view(d)
	if hosts == "" || hosts == "all" || hosts == "sub" {
		v.Hosts = r.subordinateHosts(d.Name)
	}
	if hosts == "sub" || hosts == "none" {
		v.NS = nil
	}
	if d.ClID == clID {
		return v, true, nil
	}
	v.AuthInfo = ""
	if authInfo == nil {
		return v, false, nil
	}
	if *authInfo != d.AuthInfo {
		return DomainView{}, false, errf(KindAuthInfo, "domain:authInfo", "invalid authorization information")
	}
	v.AuthInfo = d.AuthInfo
	return v, true, nil
}

// CheckDomains reports availability for each distinct name, in first-seen order.
func (r *Registry) CheckDomains(names []string) []CheckResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	var out []CheckResult
	seen := map[string]bool{}
	for _, raw := range names {
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		n, err := NormalizeName(raw)
		switch {
		case err != nil:
			out = append(out, CheckResult{Name: raw, Reason: "invalid name"})
		case r.domains[n] != nil && contains(r.domains[n].Statuses, "pendingDelete"):
			out = append(out, CheckResult{Name: raw, Reason: "Pending delete"})
		case r.domains[n] != nil:
			out = append(out, CheckResult{Name: raw, Reason: "In use"})
		default:
			out = append(out, CheckResult{Name: raw, Avail: true})
		}
	}
	return out
}

// DomainUpdate is the input for UpdateDomain (RFC 5731 §3.2.5).
type DomainUpdate struct {
	Name                     string
	AddNS, RemNS             []string // hostObj names as sent
	AddContacts, RemContacts []DomainContact
	AddStatus, RemStatus     []string
	HostAttr                 bool      // any hostAttr in add or rem (2102)
	Registrant               *string   // chg; nil = unchanged
	AuthInfo                 *string   // chg pw; nil = unchanged, "" = 2003
	SecDNS                   *DSChange // nil = no secDNS:update extension
	KeyData                  bool      // any keyData in the secDNS update (2102)
	Urgent                   bool      // secDNS:update urgent="true" (2102)
}

func validContactType(t string) bool { return t == "admin" || t == "billing" || t == "tech" }

// UpdateDomain applies add/rem/chg atomically; nothing changes on error. Gate order (tests pin it): lookup,
// sponsor, status prohibitions, empty update, hostAttr, keyData/urgent, status change, contacts, nameservers,
// registrant, authInfo, resulting NS count, DS (rem, add, cap, maxSigLife), commit.
func (r *Registry) UpdateDomain(clID string, in DomainUpdate) (DomainView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	name, err := NormalizeName(in.Name)
	if err != nil {
		return DomainView{}, err
	}
	d, ok := r.domains[name]
	if !ok {
		return DomainView{}, errf(KindNotFound, name, "domain does not exist")
	}
	if d.ClID != clID {
		return DomainView{}, errf(KindNotSponsor, name, "only the sponsoring registrar may update this domain")
	}
	if err := checkProhibited(d.Statuses, OpUpdate, in.RemStatus); err != nil {
		return DomainView{}, err
	}
	if len(in.AddNS)+len(in.RemNS)+len(in.AddContacts)+len(in.RemContacts)+len(in.AddStatus)+len(in.RemStatus) == 0 &&
		!in.HostAttr && in.Registrant == nil && in.AuthInfo == nil && in.SecDNS == nil {
		return DomainView{}, errf(KindMissing, "domain:chg", "update needs at least one of add, rem or chg")
	}
	if in.HostAttr {
		return DomainView{}, errf(KindUnimplemented, "domain:hostAttr", "hostAttr is not supported; create the host and use hostObj")
	}
	if in.KeyData {
		return DomainView{}, errf(KindUnimplemented, "secDNS:keyData", "the keyData interface is not supported; send dsData")
	}
	if in.Urgent {
		return DomainView{}, errf(KindUnimplemented, "secDNS:update", "urgent is not supported")
	}
	if sc := in.SecDNS; sc != nil && !sc.RemAll && len(sc.Rem) == 0 && len(sc.Add) == 0 && sc.MaxSigLife == nil {
		return DomainView{}, errf(KindMissing, "secDNS:update", "secDNS:update needs at least one of rem, add or chg")
	}
	statuses, err := applyStatusChange(d.Statuses, in.AddStatus, in.RemStatus, DomainClientStatuses)
	if err != nil {
		return DomainView{}, err
	}

	// contacts
	for _, c := range append(slices.Clone(in.AddContacts), in.RemContacts...) {
		if !validContactType(c.Type) {
			return DomainView{}, errf(KindSyntax, c.Type, "contact type must be admin, billing or tech")
		}
	}
	for _, c := range in.RemContacts {
		if !slices.Contains(d.Contacts, c) {
			return DomainView{}, errf(KindPolicy, c.ID, "contact is not set on this domain")
		}
	}
	for i, c := range in.AddContacts {
		if slices.Contains(in.AddContacts[:i], c) {
			return DomainView{}, errf(KindPolicy, c.ID, "duplicate contact")
		}
		if slices.Contains(d.Contacts, c) && !slices.Contains(in.RemContacts, c) {
			return DomainView{}, errf(KindPolicy, c.ID, "contact is already set on this domain")
		}
	}
	for _, c := range in.AddContacts {
		if _, ok := r.contacts[c.ID]; !ok {
			return DomainView{}, errf(KindNotFound, c.ID, "contact "+c.ID+" does not exist")
		}
	}

	// nameservers
	normAll := func(raw []string) ([]string, error) {
		out := make([]string, 0, len(raw))
		for _, s := range raw {
			n, err := NormalizeName(s)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		}
		return out, nil
	}
	addNS, err := normAll(in.AddNS)
	if err != nil {
		return DomainView{}, err
	}
	remNS, err := normAll(in.RemNS)
	if err != nil {
		return DomainView{}, err
	}
	cur := make([]string, 0, len(d.NS))
	for _, h := range d.NS {
		cur = append(cur, h.Name)
	}
	for _, n := range remNS {
		if !slices.Contains(cur, n) {
			return DomainView{}, errf(KindPolicy, n, "nameserver is not set on this domain")
		}
	}
	for i, n := range addNS {
		if slices.Contains(addNS[:i], n) {
			return DomainView{}, errf(KindPolicy, n, "duplicate nameserver")
		}
		if slices.Contains(cur, n) && !slices.Contains(remNS, n) {
			return DomainView{}, errf(KindPolicy, n, "nameserver is already set on this domain")
		}
	}
	addHosts := make([]*Host, 0, len(addNS))
	for _, n := range addNS {
		h, ok := r.hosts[n]
		if !ok {
			return DomainView{}, errf(KindNotFound, n, "host "+n+" does not exist")
		}
		addHosts = append(addHosts, h)
	}

	// chg
	registrant := d.Registrant
	if in.Registrant != nil {
		if strings.TrimSpace(*in.Registrant) == "" {
			return DomainView{}, errf(KindMissing, "domain:registrant", "registrant is required")
		}
		if _, ok := r.contacts[*in.Registrant]; !ok {
			return DomainView{}, errf(KindNotFound, *in.Registrant, "contact "+*in.Registrant+" does not exist")
		}
		registrant = *in.Registrant
	}
	authInfo := d.AuthInfo
	if in.AuthInfo != nil {
		if *in.AuthInfo == "" {
			return DomainView{}, errf(KindMissing, "domain:authInfo", "authInfo pw is required")
		}
		authInfo = *in.AuthInfo
	}

	nd := cloneDomain(d)
	nd.Statuses = statuses
	nd.Registrant = registrant
	nd.AuthInfo = authInfo
	if in.AuthInfo != nil {
		nd.AuthInfoAt = now
	}
	nd.Contacts = slices.DeleteFunc(nd.Contacts, func(c DomainContact) bool { return slices.Contains(in.RemContacts, c) })
	nd.Contacts = append(nd.Contacts, in.AddContacts...)
	sortContacts(nd.Contacts)
	nd.NS = slices.DeleteFunc(nd.NS, func(h *Host) bool { return slices.Contains(remNS, h.Name) })
	nd.NS = append(nd.NS, addHosts...)
	slices.SortFunc(nd.NS, func(a, b *Host) int { return strings.Compare(a.Name, b.Name) })
	if !nsCountOK(len(nd.NS)) {
		return DomainView{}, errf(KindPolicy, "domain:ns", "a domain needs 0 or 2 to 13 nameservers")
	}

	// DS
	ds, msl := d.DS, d.MaxSigLife
	if in.SecDNS != nil {
		if ds, err = applyDSChange(d.DS, *in.SecDNS, r.maxDS); err != nil {
			return DomainView{}, err
		}
		if in.SecDNS.MaxSigLife != nil {
			if msl, err = parseMaxSigLife(*in.SecDNS.MaxSigLife); err != nil {
				return DomainView{}, err
			}
			if len(ds) == 0 {
				return DomainView{}, errf(KindPolicy, "secDNS:maxSigLife", "maxSigLife needs at least one DS record")
			}
		}
		if len(ds) == 0 {
			msl = 0 // maxSigLife is only meaningful with DS records (RFC 5910 infData requires dsData)
		}
	}
	nd.DS, nd.MaxSigLife = ds, msl

	// commit: the only mutating statements
	r.unlinkDomain(d)
	nd.UpID = clID
	nd.UpDate = now
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	return r.view(nd), nil
}

// DomainRenew is the input for RenewDomain (RFC 5731 §3.2.3).
type DomainRenew struct{ Name, CurExpDate, Period, PeriodUnit string }

// RenewDomain extends exDate (OBJ-06). Order: lookup, sponsor, status gate, curExpDate, period, 10-year cap.
func (r *Registry) RenewDomain(clID string, in DomainRenew) (DomainView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	name, err := NormalizeName(in.Name)
	if err != nil {
		return DomainView{}, err
	}
	d, ok := r.domains[name]
	if !ok {
		return DomainView{}, errf(KindNotFound, name, "domain does not exist")
	}
	if d.ClID != clID {
		return DomainView{}, errf(KindNotSponsor, name, "only the sponsoring registrar may renew this domain")
	}
	if err := checkProhibited(d.Statuses, OpRenew, nil); err != nil {
		return DomainView{}, err
	}
	if err := checkCurExpDate(in.CurExpDate, d.ExDate); err != nil {
		return DomainView{}, err
	}
	months, err := periodToMonths(in.Period, in.PeriodUnit)
	if err != nil {
		return DomainView{}, err
	}
	newEx := AddMonths(d.ExDate, months)
	if newEx.After(AddMonths(now, maxRegistrationMonths)) {
		return DomainView{}, errf(KindPolicy, "domain:period", "renewal would extend the registration beyond 10 years")
	}
	nd := cloneDomain(d)
	nd.ExDate = newEx
	nd.UpID = clID
	nd.UpDate = now
	r.openGrace(nd, RGPRenewPeriod, now)
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	return r.view(nd), nil
}

// DeleteDomain deletes, marks pendingDelete for DeleteGrace, or (RGP on, which wins over DeleteGrace per D-03)
// enters redemptionPeriod; pending reports the latter two (handler answers 1001).
func (r *Registry) DeleteDomain(clID, name string) (pending bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return false, err
	}
	d, ok := r.domains[n]
	if !ok {
		return false, errf(KindNotFound, n, "domain does not exist")
	}
	if d.ClID != clID {
		return false, errf(KindNotSponsor, n, "only the sponsoring registrar may delete this domain")
	}
	if err := checkProhibited(d.Statuses, OpDelete, nil); err != nil {
		return false, err
	}
	if subs := r.subordinateHosts(d.Name); len(subs) > 0 {
		return false, errf(KindAssociation, subs[0], "domain has subordinate host "+subs[0])
	}
	if r.grace && addPeriodActive(d, now) {
		// LIFE-03: delete inside the add grace period purges at once (full refund, no redemption).
		r.unlinkDomain(d)
		delete(r.domains, d.Name)
		return false, nil
	}
	if r.rgp {
		nd := cloneDomain(d)
		nd.Grace = nil
		nd.Statuses = append(nd.Statuses, "pendingDelete")
		slices.Sort(nd.Statuses)
		nd.DeleteAt = now
		nd.RGP = &RGPState{Status: RGPRedemptionPeriod}
		nd.UpID, nd.UpDate = clID, now
		r.domains[nd.Name] = nd
		r.scheduleNextPurge()
		return true, nil
	}
	if r.deleteGrace <= 0 {
		r.unlinkDomain(d)
		delete(r.domains, d.Name)
		return false, nil
	}
	nd := cloneDomain(d)
	nd.Grace = nil
	nd.Statuses = append(nd.Statuses, "pendingDelete")
	slices.Sort(nd.Statuses)
	nd.DeleteAt = now
	nd.UpID = clID
	nd.UpDate = now
	// references are kept: the registrant/hosts stay linked until the purge
	r.domains[nd.Name] = nd
	r.scheduleNextPurge()
	return true, nil
}
