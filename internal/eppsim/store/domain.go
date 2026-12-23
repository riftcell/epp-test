package store

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// DomainCreate is the input for CreateDomain.
type DomainCreate struct {
	TRID       TRID            // client and server transaction ids, stored with a pending action
	Name       string          // as sent
	Period     string          // chardata as sent; "" = 12 months
	PeriodUnit string          // "y" or "m"; "" = "y"
	AuthInfo   string          // "" = generate (D-11)
	Registrant string          // contact ID; "" = missing (2003, D-08)
	Contacts   []DomainContact // as sent
	NS         []string        // hostObj names as sent
	HostAttr   bool            // any hostAttr present (2102 unless inline nameservers are enabled)
	NSAttr     []HostAttrInput // inline nameservers (hostAttr), used only when enabled
	DS         []DSInput       // secDNS dsData as sent
	MaxSigLife *string         // secDNS maxSigLife as sent; nil = absent
	KeyData    bool            // any keyData present (2102, D-13)
}

// HostAttr is one inline nameserver stored on a domain.
type HostAttr struct {
	Name  string
	Addrs []netip.Addr
}

// HostAttrInput is one domain:hostAttr as sent; an empty IP on an address means v4.
type HostAttrInput struct {
	Name  string
	Addrs []HostAddrInput
}

// HostAddrView is one rendered nameserver address; IP is "v4" or "v6".
type HostAddrView struct{ IP, Value string }

// HostAttrView is one rendered inline nameserver.
type HostAttrView struct {
	Name  string
	Addrs []HostAddrView
}

// attrGlue rejects a nameserver at or under the domain itself that has no address (2306).
func attrGlue(domainName string, in []HostAttr) error {
	for _, a := range in {
		if (a.Name == domainName || strings.HasSuffix(a.Name, "."+domainName)) && len(a.Addrs) == 0 {
			return errf(KindPolicy, a.Name, "nameserver under the domain itself needs an address")
		}
	}
	return nil
}

// normHostAttrs normalises names, rejects duplicates and parses addresses; results are sorted by name.
func normHostAttrs(in []HostAttrInput) ([]HostAttr, error) {
	out := make([]HostAttr, 0, len(in))
	for _, raw := range in {
		n, err := NormalizeName(raw.Name)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(a HostAttr) bool { return a.Name == n }) {
			return nil, errf(KindPolicy, n, "duplicate nameserver")
		}
		addrs, err := parseHostAddrs(raw.Addrs)
		if err != nil {
			return nil, err
		}
		for i, a := range addrs {
			if slices.Contains(addrs[:i], a) {
				return nil, errf(KindPolicy, raw.Addrs[i].Value, "duplicate address")
			}
		}
		sortAddrs(addrs)
		out = append(out, HostAttr{Name: n, Addrs: addrs})
	}
	slices.SortFunc(out, func(a, b HostAttr) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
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
	if in.HostAttr && !r.hostAttr {
		return DomainView{}, errf(KindUnimplemented, "domain:hostAttr", "hostAttr is not supported; create the host and use hostObj")
	}
	if in.KeyData {
		return DomainView{}, errf(KindUnimplemented, "secDNS:keyData", "the keyData interface is not supported; send dsData")
	}
	var nsAttr []HostAttr
	if in.HostAttr {
		if len(in.NS) > 0 {
			return DomainView{}, errf(KindPolicy, "domain:ns", "hostObj and hostAttr cannot be mixed on one domain")
		}
		if nsAttr, err = normHostAttrs(in.NSAttr); err != nil {
			return DomainView{}, err
		}
		if err := attrGlue(name, nsAttr); err != nil {
			return DomainView{}, err
		}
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
	if !nsCountOK(len(nsNames) + len(nsAttr)) {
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
		Registrant: in.Registrant, Contacts: contacts, NS: ns, NSAttr: nsAttr, DS: nilIfEmpty(ds), MaxSigLife: msl,
	}
	if d.AuthInfo == "" {
		d.AuthInfo = r.newAuthInfo()
	}
	if r.pending.Has(PendingCreate) {
		d.Statuses = []string{"pendingCreate"}
		r.domains[name] = d
		r.linkDomain(d)
		r.pendingActions[name] = &PendingAction{Domain: name, Kind: PendingKindCreate, Requester: clID, ClTRID: in.TRID.Cl, SvTRID: in.TRID.Sv, At: now}
		v := r.view(d)
		v.Pending = true
		return v, nil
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
	if d.Quarantine != nil && d.ClID != clID {
		return DomainView{}, false, errf(KindNotFound, n, "domain does not exist")
	}
	if d.Withdrawn && d.ClID != clID {
		return DomainView{}, false, errf(KindNotSponsor, n, "domain was withdrawn from this registrar")
	}
	v := r.view(d)
	if hosts == "" || hosts == "all" || hosts == "sub" {
		v.Hosts = r.subordinateHosts(d.Name)
	}
	if hosts == "sub" || hosts == "none" {
		v.NS, v.NSAttr = nil, nil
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
		case r.domains[n] != nil && r.domains[n].Quarantine != nil:
			out = append(out, CheckResult{Name: raw, Reason: "In quarantine"})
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
	TRID                     TRID // client and server transaction ids, stored with a pending action
	Name                     string
	AddNS, RemNS             []string // hostObj names as sent
	AddContacts, RemContacts []DomainContact
	AddStatus, RemStatus     []string
	HostAttr                 bool            // any hostAttr in add or rem (2102 unless inline nameservers are enabled)
	AddAttr                  []HostAttrInput // hostAttr names to add (inline nameservers enabled)
	RemAttr                  []string        // hostAttr names to remove; matched by name only
	Registrant               *string         // chg; nil = unchanged
	AuthInfo                 *string         // chg pw; nil = unchanged, "" = 2003
	SecDNS                   *DSChange       // nil = no secDNS:update extension
	KeyData                  bool            // any keyData in the secDNS update (2102)
	Urgent                   bool            // secDNS:update urgent="true" (2102)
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
	nd, err := r.planUpdateLocked(clID, d, in, now, true)
	if err != nil {
		return DomainView{}, err
	}
	if r.pending.Has(PendingUpdate) {
		return r.requestPendingLocked(d, &PendingAction{Kind: PendingKindUpdate, Update: cloneDomainUpdate(&in)}, clID, in.TRID, now), nil
	}
	r.commitDomainLocked(d, nd)
	return r.view(nd), nil
}

// planUpdateLocked validates an update against d and returns the resulting domain without changing any state.
// gate false skips the status prohibition check (used when a pending update is approved). Caller holds r.mu.
func (r *Registry) planUpdateLocked(clID string, d *Domain, in DomainUpdate, now time.Time, gate bool) (*Domain, error) {
	if gate {
		if err := checkProhibited(d.Statuses, OpUpdate, in.RemStatus); err != nil {
			return nil, err
		}
	}
	if len(in.AddNS)+len(in.RemNS)+len(in.AddContacts)+len(in.RemContacts)+len(in.AddStatus)+len(in.RemStatus) == 0 &&
		!in.HostAttr && in.Registrant == nil && in.AuthInfo == nil && in.SecDNS == nil {
		return nil, errf(KindMissing, "domain:chg", "update needs at least one of add, rem or chg")
	}
	if in.HostAttr && !r.hostAttr {
		return nil, errf(KindUnimplemented, "domain:hostAttr", "hostAttr is not supported; create the host and use hostObj")
	}
	if in.KeyData {
		return nil, errf(KindUnimplemented, "secDNS:keyData", "the keyData interface is not supported; send dsData")
	}
	if in.Urgent {
		return nil, errf(KindUnimplemented, "secDNS:update", "urgent is not supported")
	}
	if sc := in.SecDNS; sc != nil && !sc.RemAll && len(sc.Rem) == 0 && len(sc.Add) == 0 && sc.MaxSigLife == nil {
		return nil, errf(KindMissing, "secDNS:update", "secDNS:update needs at least one of rem, add or chg")
	}
	statuses, err := applyStatusChange(d.Statuses, in.AddStatus, in.RemStatus, DomainClientStatuses)
	if err != nil {
		return nil, err
	}

	// contacts
	for _, c := range append(slices.Clone(in.AddContacts), in.RemContacts...) {
		if !validContactType(c.Type) {
			return nil, errf(KindSyntax, c.Type, "contact type must be admin, billing or tech")
		}
	}
	for _, c := range in.RemContacts {
		if !slices.Contains(d.Contacts, c) {
			return nil, errf(KindPolicy, c.ID, "contact is not set on this domain")
		}
	}
	for i, c := range in.AddContacts {
		if slices.Contains(in.AddContacts[:i], c) {
			return nil, errf(KindPolicy, c.ID, "duplicate contact")
		}
		if slices.Contains(d.Contacts, c) && !slices.Contains(in.RemContacts, c) {
			return nil, errf(KindPolicy, c.ID, "contact is already set on this domain")
		}
	}
	for _, c := range in.AddContacts {
		if _, ok := r.contacts[c.ID]; !ok {
			return nil, errf(KindNotFound, c.ID, "contact "+c.ID+" does not exist")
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
		return nil, err
	}
	remNS, err := normAll(in.RemNS)
	if err != nil {
		return nil, err
	}
	cur := make([]string, 0, len(d.NS))
	for _, h := range d.NS {
		cur = append(cur, h.Name)
	}
	for _, n := range remNS {
		if !slices.Contains(cur, n) {
			return nil, errf(KindPolicy, n, "nameserver is not set on this domain")
		}
	}
	for i, n := range addNS {
		if slices.Contains(addNS[:i], n) {
			return nil, errf(KindPolicy, n, "duplicate nameserver")
		}
		if slices.Contains(cur, n) && !slices.Contains(remNS, n) {
			return nil, errf(KindPolicy, n, "nameserver is already set on this domain")
		}
	}
	addHosts := make([]*Host, 0, len(addNS))
	for _, n := range addNS {
		h, ok := r.hosts[n]
		if !ok {
			return nil, errf(KindNotFound, n, "host "+n+" does not exist")
		}
		addHosts = append(addHosts, h)
	}

	addAttr, remAttr, err := r.planAttrUpdate(d, in)
	if err != nil {
		return nil, err
	}

	// chg
	registrant := d.Registrant
	if in.Registrant != nil {
		if strings.TrimSpace(*in.Registrant) == "" {
			return nil, errf(KindMissing, "domain:registrant", "registrant is required")
		}
		if _, ok := r.contacts[*in.Registrant]; !ok {
			return nil, errf(KindNotFound, *in.Registrant, "contact "+*in.Registrant+" does not exist")
		}
		registrant = *in.Registrant
	}
	authInfo := d.AuthInfo
	if in.AuthInfo != nil {
		if *in.AuthInfo == "" {
			return nil, errf(KindMissing, "domain:authInfo", "authInfo pw is required")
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
	nd.NSAttr = slices.DeleteFunc(nd.NSAttr, func(a HostAttr) bool { return slices.Contains(remAttr, a.Name) })
	nd.NSAttr = append(nd.NSAttr, addAttr...)
	slices.SortFunc(nd.NSAttr, func(a, b HostAttr) int { return strings.Compare(a.Name, b.Name) })
	if len(nd.NSAttr) == 0 {
		nd.NSAttr = nil
	}
	if len(nd.NS) > 0 && len(nd.NSAttr) > 0 {
		return nil, errf(KindPolicy, "domain:ns", "hostObj and hostAttr cannot be mixed on one domain")
	}
	if !nsCountOK(len(nd.NS) + len(nd.NSAttr)) {
		return nil, errf(KindPolicy, "domain:ns", "a domain needs 0 or 2 to 13 nameservers")
	}

	// DS
	ds, msl := d.DS, d.MaxSigLife
	if in.SecDNS != nil {
		if ds, err = applyDSChange(d.DS, *in.SecDNS, r.maxDS); err != nil {
			return nil, err
		}
		if in.SecDNS.MaxSigLife != nil {
			if msl, err = parseMaxSigLife(*in.SecDNS.MaxSigLife); err != nil {
				return nil, err
			}
			if len(ds) == 0 {
				return nil, errf(KindPolicy, "secDNS:maxSigLife", "maxSigLife needs at least one DS record")
			}
		}
		if len(ds) == 0 {
			msl = 0 // maxSigLife is only meaningful with DS records (RFC 5910 infData requires dsData)
		}
	}
	nd.DS, nd.MaxSigLife = ds, msl

	nd.UpID = clID
	nd.UpDate = now
	return nd, nil
}

// planAttrUpdate validates the hostAttr part of an update and returns normalised add and rem names.
func (r *Registry) planAttrUpdate(d *Domain, in DomainUpdate) ([]HostAttr, []string, error) {
	if !in.HostAttr {
		return nil, nil, nil
	}
	add, err := normHostAttrs(in.AddAttr)
	if err != nil {
		return nil, nil, err
	}
	rem := make([]string, 0, len(in.RemAttr))
	for _, raw := range in.RemAttr {
		n, err := NormalizeName(raw)
		if err != nil {
			return nil, nil, err
		}
		rem = append(rem, n)
	}
	for _, n := range rem {
		if !slices.ContainsFunc(d.NSAttr, func(a HostAttr) bool { return a.Name == n }) {
			return nil, nil, errf(KindNotFound, n, "nameserver not set on this domain")
		}
	}
	for _, a := range add {
		if slices.ContainsFunc(d.NSAttr, func(x HostAttr) bool { return x.Name == a.Name }) && !slices.Contains(rem, a.Name) {
			return nil, nil, errf(KindPolicy, a.Name, "nameserver is already set on this domain")
		}
	}
	if err := attrGlue(d.Name, add); err != nil {
		return nil, nil, err
	}
	return add, rem, nil
}

// commitDomainLocked replaces old with nd, relinking references. Caller holds r.mu (write).
func (r *Registry) commitDomainLocked(old, nd *Domain) {
	r.unlinkDomain(old)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
}

// DomainRenew is the input for RenewDomain (RFC 5731 §3.2.3).
type DomainRenew struct {
	Name, CurExpDate, Period, PeriodUnit string
	TRID                                 TRID
}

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
	if d.Quarantine != nil {
		return r.restoreFromQuarantineLocked(d, clID, in, now)
	}
	if r.scheduledDeleteLocks && !d.DelDate.IsZero() {
		return DomainView{}, errf(KindProhibited, name, "domain has a scheduled delete")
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
	if r.pending.Has(PendingRenew) {
		return r.requestPendingLocked(d, &PendingAction{Kind: PendingKindRenew, RenewExpiry: newEx}, clID, in.TRID, now), nil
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

// DeleteDomain deletes, marks pendingDelete for DeleteGrace, enters quarantine, or (RGP on, which wins over
// DeleteGrace per D-03) enters redemptionPeriod; pending reports the RGP and delete-grace outcomes (handler
// answers 1001).
func (r *Registry) DeleteDomain(clID, name string) (pending bool, err error) {
	return r.DeleteDomainOpts(clID, name, DeleteOptions{})
}
