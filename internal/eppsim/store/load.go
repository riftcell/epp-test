package store

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// Snapshot is a policy-free, order-preserving description of a registry's contents.
// Load consumes it (Phase 12 seed, D-04..D-06); Registry.Snapshot produces it (GET /state).
type Snapshot struct {
	Contacts  []SnapContact
	Domains   []SnapDomain
	Hosts     []SnapHost
	Transfers []SnapTransfer // pending transfers only
	Messages  []SnapMessage
	// ContactTransfers lists pending contact transfers (requires contact transfer mode).
	ContactTransfers []SnapContactTransfer
	// Pending lists the pending actions awaiting approval. State visibility only: Load does not restore them.
	Pending []SnapPending `json:",omitempty" yaml:",omitempty"`
}

// SnapPending describes one pending action.
type SnapPending struct {
	Domain, Kind, Requester string
	ClTRID, SvTRID          string `json:",omitempty" yaml:",omitempty"`
	At                      time.Time
}

// SnapContactTransfer describes one pending contact transfer.
type SnapContactTransfer struct {
	Contact, ReID string
	ReDate        time.Time
}

// SnapContact describes one contact.
type SnapContact struct {
	ID, ClID, CrID, UpID string
	CrDate, UpDate       time.Time
	AuthInfo             string // "" = generate from the registry PRNG
	Statuses             []string
	Postal               []PostalInfo
	Voice, Fax           *Phone
	Email                string
	Disclose             *Disclose
	TrDate               time.Time // last transfer completion; requires contact transfer mode
}

// SnapHostAttr is one inline nameserver of a domain.
type SnapHostAttr struct {
	Name  string
	Addrs []string
}

// SnapDomain describes one domain.
type SnapDomain struct {
	Name, ClID, CrID, UpID         string
	CrDate, UpDate, ExDate, TrDate time.Time
	DeleteAt                       time.Time // only with pendingDelete; zero = clock now
	AuthInfo                       string
	Statuses                       []string // client*, server*, pendingDelete
	Registrant                     string
	Contacts                       []DomainContact
	NS                             []string         // host names
	NSAttr                         []SnapHostAttr   // inline nameservers; requires host attr mode, excludes NS
	Withdrawn                      bool             // withdrawn to the pseudo-registrar (nic.at); requires ClID == the profile's pseudo-registrar
	ZD                             *bool            // zd flag given with the withdraw; requires Withdrawn
	DS                             []DSRecord       // secDNS dsData; syntax-checked, digest-length policy and the DS cap are not enforced (D-04)
	MaxSigLife                     int              // 0 = unset; requires DS
	RegistryLock                   bool             // registry lock marker; requires the three lock statuses in Statuses
	LockAdded                      []string         // statuses the lock owns; nil with RegistryLock = all three
	Suspended                      bool             // suspension marker; requires serverHold
	HoldAdded                      bool             // suspend owns serverHold (false: it pre-existed)
	Grace                          []GraceWindow    // active grace windows; requires RGP and grace mode. nil + grace on = derived from crDate/trDate
	ScheduledDelete                time.Time        // EURid scheduled delete date; requires scheduled-delete mode, excludes pendingDelete
	Quarantine                     *QuarantineState // quarantine mode only; requires pendingDelete, excludes RGP
	Case                           *SnapCase        // open verification case; excludes pendingDelete, RGP and quarantine
	RGP                            *RGPState        // RGP mode only; requires pendingDelete. Zero ResTime/PDStart = clock now. nil + pendingDelete + RGP on = redemptionPeriod
}

// SnapCase is an open verification case on a domain.
type SnapCase struct {
	Opened, Deactivate, Delete time.Time
	Held, HoldAdded            bool
}

// SnapHost describes one host.
type SnapHost struct {
	Name, ClID, CrID, UpID string
	CrDate, UpDate         time.Time
	Statuses               []string
	Addrs                  []netip.Addr
}

// SnapTransfer describes one pending transfer.
type SnapTransfer struct {
	Domain, ReID string
	ReDate       time.Time
	Months       int              // 0 = 12
	Ext          *SnapTransferExt // vendor payload (internetx domaintransfer); nil when none
	NackReason   int              // vendor reject reason recorded on the request; 0 = none
}

// SnapTransferExt is the vendor payload stored with a transfer request. Syntax is validated at Load; existence
// and ownership are not (they are checked when the transfer completes).
type SnapTransferExt struct {
	NS         []string
	NSAttr     []SnapHostAttr
	Registrant string
	Contacts   []DomainContact
	NSEntry    []string
}

// SnapMessage describes one poll message.
type SnapMessage struct {
	ID       int // output only; Load ignores it
	ClID     string
	QDate    time.Time // zero = clock now
	Text     string
	ResData  string
	Ext      string
	Transfer *TransferView
	Pan      *PanView
}

// Load fills an empty registry from s without applying EPP command policy (Phase 12 D-04): only referential
// and syntax validation. All problems are reported together; on any error the registry is left empty.
func (r *Registry) Load(s Snapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loadLocked(s)
}

// Reset reinitialises the registry in place (counters, PRNG, objects, queues) and loads s, all under
// one write lock, so the *Registry pointer held by Server.global stays valid (Phase 12 D-08).
// On a load error the registry is left empty and the error returned.
func (r *Registry) Reset(o Options, s Snapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.init(o)
	return r.loadLocked(s)
}

// loadErrs collects validation failures as `<kind> "<key>": <field>: <cause>`.
type loadErrs []error

func (e *loadErrs) add(kind, key, field string, cause error) {
	*e = append(*e, fmt.Errorf("%s %q: %s: %w", kind, key, field, cause))
}

func (e *loadErrs) addf(kind, key, field, format string, args ...any) {
	e.add(kind, key, field, fmt.Errorf(format, args...))
}

func nilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

func sortedUnique(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return nilIfEmpty(slices.Compact(out))
}

// checkSeedStatuses validates statuses against allowed (plus extra) and reports each problem.
func checkSeedStatuses(errs *loadErrs, kind, key string, statuses, allowed []string, domain bool) {
	for _, st := range statuses {
		switch {
		case st == "ok" || st == "inactive" || st == "linked":
			errs.addf(kind, key, "statuses", "status %q is derived and cannot be seeded", st)
		case st == "pendingTransfer" && domain:
			errs.addf(kind, key, "statuses", "status %q: use transfers: to seed a pending transfer", st)
		case !domain && contains(ServerStatuses, st):
			errs.addf(kind, key, "statuses", "status %q: server statuses are domain-only", st)
		case !contains(allowed, st):
			errs.addf(kind, key, "statuses", "status %q is not allowed here", st)
		}
	}
}

func (r *Registry) loadLocked(s Snapshot) error {
	if r.count() > 0 || len(r.queues) > 0 || r.nextDomain+r.nextContact+r.nextHost+r.nextMsg > 0 {
		return errors.New("store: Load needs an empty registry")
	}
	var errs loadErrs
	if n := len(s.Contacts) + len(s.Domains) + len(s.Hosts); r.maxObjects > 0 && n > r.maxObjects {
		errs = append(errs, fmt.Errorf("max-objects: snapshot has %d objects, limit %d", n, r.maxObjects))
	}
	r.loadContacts(&errs, s.Contacts)
	r.loadDomains(&errs, s.Domains)
	r.loadHosts(&errs, s.Hosts)
	r.linkLoaded(&errs, s.Domains)
	r.loadTransfers(&errs, s.Transfers)
	r.loadContactTransfers(&errs, s.ContactTransfers)
	r.loadMessages(&errs, s.Messages)
	if len(errs) == 0 {
		r.scheduleNextEvent()
		if err := r.checkInvariantsLocked(); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		r.init(r.opts)
		return errors.Join(errs...)
	}
	return nil
}

func (r *Registry) loadContacts(errs *loadErrs, in []SnapContact) {
	for _, sc := range in {
		id := sc.ID
		if err := validContactID(id); err != nil {
			errs.add("contact", id, "id", err)
			continue
		}
		if _, dup := r.contacts[id]; dup {
			errs.addf("contact", id, "id", "duplicate contact id")
			continue
		}
		if sc.ClID == "" {
			errs.addf("contact", id, "clID", "sponsor is required")
		}
		if sc.CrDate.IsZero() {
			errs.addf("contact", id, "crDate", "required")
		} else if !sc.UpDate.IsZero() && sc.UpDate.Before(sc.CrDate) {
			errs.addf("contact", id, "upDate", "before crDate")
		}
		if len(sc.Postal) < 1 || len(sc.Postal) > 2 {
			errs.addf("contact", id, "postal", "1 or 2 postal blocks are required")
		}
		for _, p := range sc.Postal {
			if err := checkPostalType(p.Type); err != nil {
				errs.add("contact", id, "postal", err)
			} else if err := checkPostalEntry(p); err != nil {
				errs.add("contact", id, "postal", err)
			}
		}
		postal := slices.Clone(sc.Postal)
		for i := range postal {
			postal[i].Addr.Street = slices.Clone(postal[i].Addr.Street)
		}
		if err := checkPostalSet(postal); err != nil {
			errs.add("contact", id, "postal", err)
		}
		sortPostal(postal)
		if err := checkPhone(sc.Voice, "voice must be E.164 such as +43.1234567"); err != nil {
			errs.add("contact", id, "voice", err)
		}
		if err := checkPhone(sc.Fax, "fax must be E.164 such as +43.1234567"); err != nil {
			errs.add("contact", id, "fax", err)
		}
		if err := checkEmail(sc.Email); err != nil {
			errs.add("contact", id, "email", err)
		}
		checkSeedStatuses(errs, "contact", id, sc.Statuses, ContactClientStatuses, false)

		r.nextContact++
		c := &Contact{
			ID: id, ROID: fmt.Sprintf("C%d-MOCK", r.nextContact), Statuses: sortedUnique(sc.Statuses),
			Postal: postal, Email: sc.Email, AuthInfo: sc.AuthInfo,
			ClID: sc.ClID, CrID: sc.CrID, UpID: sc.UpID, CrDate: sc.CrDate, UpDate: sc.UpDate,
		}
		if !sc.TrDate.IsZero() {
			switch {
			case !r.contactTransfer:
				errs.addf("contact", id, "trDate", "requires contact transfer")
			case sc.TrDate.Before(sc.CrDate):
				errs.addf("contact", id, "trDate", "before crDate")
			default:
				c.TrDate = sc.TrDate
				c.Transfer = &TransferRecord{Status: TrClientApproved, ReID: c.ClID, ReDate: sc.TrDate, AcDate: sc.TrDate}
			}
		}
		if c.CrID == "" {
			c.CrID = c.ClID
		}
		if sc.Voice != nil {
			v := *sc.Voice
			c.Voice = &v
		}
		if sc.Fax != nil {
			f := *sc.Fax
			c.Fax = &f
		}
		if sc.Disclose != nil {
			d := *sc.Disclose
			d.Elements = slices.Clone(sc.Disclose.Elements)
			c.Disclose = &d
		}
		if c.AuthInfo == "" && !r.allowEmptyContactAuth {
			c.AuthInfo = r.newAuthInfo()
		}
		r.contacts[id] = c
	}
}

func (r *Registry) loadDomains(errs *loadErrs, in []SnapDomain) {
	allowed := slices.Concat(DomainClientStatuses, ServerStatuses, []string{"pendingDelete"})
	for _, sd := range in {
		name, err := NormalizeName(sd.Name)
		if err != nil {
			errs.add("domain", sd.Name, "name", err)
			continue
		}
		if _, dup := r.domains[name]; dup {
			errs.addf("domain", name, "name", "duplicate domain")
			continue
		}
		if sd.ClID == "" {
			errs.addf("domain", name, "clID", "sponsor is required")
		}
		switch {
		case sd.CrDate.IsZero():
			errs.addf("domain", name, "crDate", "required")
		case sd.ExDate.IsZero():
			errs.addf("domain", name, "exDate", "required")
		default:
			if sd.ExDate.Before(sd.CrDate) {
				errs.addf("domain", name, "exDate", "before crDate")
			}
			if !sd.UpDate.IsZero() && sd.UpDate.Before(sd.CrDate) {
				errs.addf("domain", name, "upDate", "before crDate")
			}
			if !sd.TrDate.IsZero() && sd.TrDate.Before(sd.CrDate) {
				errs.addf("domain", name, "trDate", "before crDate")
			}
		}
		if sd.Registrant == "" || r.contacts[sd.Registrant] == nil {
			errs.addf("domain", name, "registrant", "contact %q does not exist", sd.Registrant)
		}
		cs := slices.Clone(sd.Contacts)
		for _, c := range cs {
			if !validContactType(c.Type) {
				errs.addf("domain", name, "contacts", "contact type %q must be admin, billing or tech", c.Type)
			} else if r.contacts[c.ID] == nil {
				errs.addf("domain", name, "contacts", "contact %q does not exist", c.ID)
			}
		}
		sortContacts(cs)
		for i := 1; i < len(cs); i++ {
			if cs[i] == cs[i-1] {
				errs.addf("domain", name, "contacts", "duplicate contact %s/%s", cs[i].Type, cs[i].ID)
			}
		}
		checkSeedStatuses(errs, "domain", name, sd.Statuses, allowed, true)
		st := sortedUnique(sd.Statuses)
		pd := contains(st, "pendingDelete")
		if pd && (contains(st, "clientDeleteProhibited") || contains(st, "serverDeleteProhibited")) {
			errs.addf("domain", name, "statuses", "pendingDelete excludes clientDeleteProhibited and serverDeleteProhibited")
		}
		deleteAt := time.Time{}
		if pd {
			if deleteAt = sd.DeleteAt; deleteAt.IsZero() {
				deleteAt = r.clock.Now()
			}
		}

		var lockAdded []string
		if sd.RegistryLock {
			lockAdded = r.loadLockMarker(errs, name, sd, st)
		}
		if sd.Suspended && !contains(st, "serverHold") {
			errs.addf("domain", name, "suspended", "suspended requires serverHold")
		}

		ds := r.loadDS(errs, name, sd)
		rgp := r.loadRGP(errs, name, sd, pd, deleteAt)
		grace := r.loadGrace(errs, name, sd, pd)

		quar := r.loadQuarantine(errs, name, sd, pd, deleteAt)
		vc := r.loadCase(errs, name, sd, st, pd)
		r.nextDomain++
		d := &Domain{
			Name: name, ROID: fmt.Sprintf("%d-MOCK", r.nextDomain), ClID: sd.ClID, CrID: sd.CrID, UpID: sd.UpID,
			CrDate: sd.CrDate, UpDate: sd.UpDate, ExDate: sd.ExDate, TrDate: sd.TrDate,
			AuthInfo: sd.AuthInfo, AuthInfoAt: r.clock.Now(), Statuses: st, Registrant: sd.Registrant, Contacts: nilIfEmpty(cs), DeleteAt: deleteAt,
			DS: ds, MaxSigLife: sd.MaxSigLife, RGP: rgp, Grace: grace, DelDate: sd.ScheduledDelete, Quarantine: quar,
			RegistryLock: sd.RegistryLock, LockAdded: lockAdded, Suspended: sd.Suspended, HoldAdded: sd.Suspended && sd.HoldAdded, Case: vc,
		}
		if d.CrID == "" {
			d.CrID = d.ClID
		}
		r.loadWithdraw(errs, name, sd, d)
		if d.AuthInfo == "" {
			d.AuthInfo = r.newAuthInfo()
		}
		if !sd.TrDate.IsZero() {
			d.Transfer = &TransferRecord{
				Status: TrClientApproved, ReID: d.ClID, ReDate: sd.TrDate, AcDate: sd.TrDate,
				Months: 12, ExDate: d.ExDate,
			}
		}
		r.domains[name] = d
	}
}

// loadLockMarker validates a seeded registry lock marker and returns the owned statuses (all three when unspecified).
func (r *Registry) loadLockMarker(errs *loadErrs, name string, sd SnapDomain, st []string) []string {
	for _, ls := range lockStatuses {
		if !contains(st, ls) {
			errs.addf("domain", name, "registryLock", "registryLock requires serverDeleteProhibited, serverTransferProhibited and serverUpdateProhibited")
			return nil
		}
	}
	if len(sd.LockAdded) == 0 {
		return slices.Clone(lockStatuses)
	}
	owned := sortedUnique(sd.LockAdded)
	for _, o := range owned {
		if !contains(lockStatuses, o) {
			errs.addf("domain", name, "registryLockOwned", "%q must be one of serverDeleteProhibited, serverTransferProhibited, serverUpdateProhibited", o)
		}
	}
	return owned
}

// loadGrace validates seeded grace windows (stored sorted in fixed kind order) or, when none are given and grace is
// on, derives addPeriod from crDate and transferPeriod from trDate if still in the future. Renew and autoRenew
// windows are never derived.
func (r *Registry) loadGrace(errs *loadErrs, name string, sd SnapDomain, pd bool) []GraceWindow {
	if len(sd.Grace) == 0 {
		if !r.grace || pd {
			return nil
		}
		now := r.clock.Now()
		var out []GraceWindow
		if end := sd.CrDate.Add(r.addGrace); end.After(now) {
			out = append(out, GraceWindow{Kind: RGPAddPeriod, End: end})
		}
		if !sd.TrDate.IsZero() {
			if end := sd.TrDate.Add(r.transferGrace); end.After(now) {
				out = append(out, GraceWindow{Kind: RGPTransferPeriod, End: end})
			}
		}
		return out
	}
	if !r.rgp || !r.grace {
		errs.addf("domain", name, "grace", "requires RGP mode and grace mode (--rgp --grace)")
		return nil
	}
	if pd {
		errs.addf("domain", name, "grace", "not allowed on a pendingDelete domain")
		return nil
	}
	var out []GraceWindow
	seen := map[string]bool{}
	for _, w := range sd.Grace {
		switch {
		case graceRank(w.Kind) >= len(graceOrder):
			errs.addf("domain", name, "grace", "type %q must be addPeriod, renewPeriod, autoRenewPeriod or transferPeriod", w.Kind)
		case seen[w.Kind]:
			errs.addf("domain", name, "grace", "duplicate window %q", w.Kind)
		case w.End.IsZero():
			errs.addf("domain", name, "grace", "window %q needs an end", w.Kind)
		default:
			seen[w.Kind] = true
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b GraceWindow) int { return graceRank(a.Kind) - graceRank(b.Kind) })
	return out
}

// loadDS validates and canonicalises a seeded domain's DS records and maxSigLife. The digest-length policy and the
// DS cap are not enforced on seeds (a seed over the cap sets relaxedDS).
func (r *Registry) loadDS(errs *loadErrs, name string, sd SnapDomain) []DSRecord {
	var out []DSRecord
	for _, d := range sd.DS {
		d.Digest = strings.ToUpper(d.Digest)
		if err := validDSSyntax(d); err != nil {
			errs.addf("domain", name, "dsData", "%s: %v", dsLabel(d), err)
			continue
		}
		if slices.Contains(out, d) {
			errs.addf("domain", name, "dsData", "duplicate DS record %s", dsLabel(d))
			continue
		}
		out = append(out, d)
	}
	if r.maxDS > 0 && len(out) > r.maxDS {
		r.relaxedDS = true
	}
	switch {
	case sd.MaxSigLife < 0 || sd.MaxSigLife > math.MaxInt32:
		errs.addf("domain", name, "maxSigLife", "must be between 1 and 2147483647")
	case sd.MaxSigLife > 0 && len(sd.DS) == 0:
		errs.addf("domain", name, "maxSigLife", "needs at least one dsData record")
	}
	return out
}

// loadRGP validates a seeded domain's RGP sub-state and returns a private copy (or the default
// redemptionPeriod for a pendingDelete domain without a block when RGP is on).
func (r *Registry) loadRGP(errs *loadErrs, name string, sd SnapDomain, pd bool, deleteAt time.Time) *RGPState {
	if sd.RGP == nil {
		if r.rgp && pd {
			return &RGPState{Status: RGPRedemptionPeriod}
		}
		return nil
	}
	g := *sd.RGP
	switch {
	case !r.rgp:
		errs.addf("domain", name, "rgp", "requires RGP mode (--rgp)")
		return nil
	case !pd:
		errs.addf("domain", name, "rgp", "requires status pendingDelete")
		return nil
	}
	switch g.Status {
	case RGPRedemptionPeriod, RGPPendingRestore, RGPPendingDelete:
	default:
		errs.addf("domain", name, "rgp", "status must be redemptionPeriod, pendingRestore or pendingDelete")
		return nil
	}
	if !g.ResTime.IsZero() && g.Status != RGPPendingRestore {
		errs.addf("domain", name, "rgp", "resTime is only valid with status pendingRestore")
	}
	if !g.PDStart.IsZero() && g.Status != RGPPendingDelete {
		errs.addf("domain", name, "rgp", "pendingDeleteStart is only valid with status pendingDelete")
	}
	if g.Status == RGPPendingRestore && g.ResTime.IsZero() {
		g.ResTime = r.clock.Now()
	}
	if g.Status == RGPPendingDelete && g.PDStart.IsZero() {
		g.PDStart = r.clock.Now()
	}
	if !g.ResTime.IsZero() && g.ResTime.Before(deleteAt) {
		errs.addf("domain", name, "rgp", "resTime before deleteAt")
	}
	if !g.PDStart.IsZero() && g.PDStart.Before(deleteAt) {
		errs.addf("domain", name, "rgp", "pendingDeleteStart before deleteAt")
	}
	return &g
}

func (r *Registry) loadHosts(errs *loadErrs, in []SnapHost) {
	for _, sh := range in {
		name, err := NormalizeName(sh.Name)
		if err != nil {
			errs.add("host", sh.Name, "name", err)
			continue
		}
		if _, dup := r.hosts[name]; dup {
			errs.addf("host", name, "name", "duplicate host")
			continue
		}
		if sh.ClID == "" {
			errs.addf("host", name, "clID", "sponsor is required")
		}
		if sh.CrDate.IsZero() {
			errs.addf("host", name, "crDate", "required")
		} else if !sh.UpDate.IsZero() && sh.UpDate.Before(sh.CrDate) {
			errs.addf("host", name, "upDate", "before crDate")
		}
		checkSeedStatuses(errs, "host", name, sh.Statuses, HostClientStatuses, false)
		var addrs []netip.Addr
		for _, a := range sh.Addrs {
			version := "v6"
			if a.Is4() {
				version = "v4"
			}
			ip, err := parseHostAddr(HostAddrInput{IP: version, Value: a.String()})
			if err != nil {
				errs.add("host", name, "addrs", err)
				continue
			}
			addrs = append(addrs, ip)
		}
		sortAddrs(addrs)
		if len(addrs) > 0 && r.parentOf(name) == "" {
			errs.addf("host", name, "addrs", "glue needs a parent domain in the snapshot")
		}
		r.nextHost++
		h := &Host{
			Name: name, ROID: fmt.Sprintf("H%d-MOCK", r.nextHost), Statuses: sortedUnique(sh.Statuses), Addrs: addrs,
			ClID: sh.ClID, CrID: sh.CrID, UpID: sh.UpID, CrDate: sh.CrDate, UpDate: sh.UpDate,
		}
		if h.CrID == "" {
			h.CrID = h.ClID
		}
		r.hosts[name] = h
	}
}

// loadHostAttrs parses seeded inline nameservers into sorted, normalised form.
func loadHostAttrs(in []SnapHostAttr) ([]HostAttr, error) {
	conv := make([]HostAttrInput, 0, len(in))
	for _, a := range in {
		hi := HostAttrInput{Name: a.Name}
		for _, s := range a.Addrs {
			ip, err := netip.ParseAddr(strings.TrimSpace(s))
			if err != nil {
				return nil, errf(KindSyntax, s, "invalid IP address")
			}
			kind := "v4"
			if ip.Is6() {
				kind = "v6"
			}
			hi.Addrs = append(hi.Addrs, HostAddrInput{IP: kind, Value: s})
		}
		conv = append(conv, hi)
	}
	return normHostAttrs(conv)
}

// linkLoaded resolves nameserver names to stored hosts and records the reverse references.
func (r *Registry) linkLoaded(errs *loadErrs, in []SnapDomain) {
	for _, sd := range in {
		dn, err := NormalizeName(sd.Name)
		if err != nil {
			continue
		}
		d := r.domains[dn]
		if d == nil {
			continue
		}
		seen := map[*Host]bool{}
		for _, raw := range sd.NS {
			hn, err := NormalizeName(raw)
			if err != nil {
				errs.add("domain", dn, "ns", err)
				continue
			}
			h := r.hosts[hn]
			switch {
			case h == nil:
				errs.addf("domain", dn, "ns", "host %q does not exist", hn)
			case seen[h]:
				errs.addf("domain", dn, "ns", "host %q listed twice", hn)
			default:
				seen[h] = true
				d.NS = append(d.NS, h)
			}
		}
		if len(sd.NSAttr) > 0 {
			if !r.hostAttr {
				errs.addf("domain", dn, "nsAttr", "requires host attr mode")
			}
			if len(d.NS) > 0 {
				errs.addf("domain", dn, "nsAttr", "excludes ns")
			}
			attrs, err := loadHostAttrs(sd.NSAttr)
			if err != nil {
				errs.add("domain", dn, "nsAttr", err)
			}
			d.NSAttr = attrs
		}
		if !nsCountOK(len(d.NS) + len(d.NSAttr)) {
			r.relaxedNS = true
		}
		r.linkDomain(d)
	}
}

func (r *Registry) loadTransfers(errs *loadErrs, in []SnapTransfer) {
	done := map[string]bool{}
	for _, st := range in {
		name, err := NormalizeName(st.Domain)
		if err != nil {
			errs.add("transfer", st.Domain, "domain", err)
			continue
		}
		d := r.domains[name]
		switch {
		case d == nil:
			errs.addf("transfer", name, "domain", "domain %q does not exist", name)
			continue
		case done[name]:
			errs.addf("transfer", name, "domain", "more than one transfer for this domain")
			continue
		case contains(d.Statuses, "pendingDelete"):
			errs.addf("transfer", name, "domain", "domain is pendingDelete")
			continue
		}
		done[name] = true
		months := st.Months
		if months == 0 {
			months = 12
		}
		switch {
		case st.ReID == "" || st.ReID == d.ClID:
			errs.addf("transfer", name, "reID", "requesting registrar must be set and differ from the sponsor %q", d.ClID)
		case months < 12 || months > maxRegistrationMonths:
			errs.addf("transfer", name, "months", "%d is outside 12..%d", months, maxRegistrationMonths)
		case st.ReDate.IsZero():
			errs.addf("transfer", name, "reDate", "required")
		default:
			acDate := st.ReDate
			if r.transferWindow > 0 {
				acDate = st.ReDate.Add(r.transferWindow)
			}
			ext := r.loadTransferExt(errs, name, st)
			d.Transfer = &TransferRecord{
				Status: TrPending, ReID: st.ReID, AcID: d.ClID, ReDate: st.ReDate, AcDate: acDate,
				Months: months, ExDate: AddMonths(d.ExDate, months), Ext: ext, NackReason: st.NackReason,
			}
			d.Statuses = sortedUnique(append(slices.Clone(d.Statuses), "pendingTransfer"))
		}
	}
}

func (r *Registry) loadContactTransfers(errs *loadErrs, in []SnapContactTransfer) {
	done := map[string]bool{}
	for _, st := range in {
		id := st.Contact
		c := r.contacts[id]
		switch {
		case !r.contactTransfer:
			errs.addf("contactTransfer", id, "contact", "requires contact transfer (--contact-transfer)")
			continue
		case c == nil:
			errs.addf("contactTransfer", id, "contact", "contact %q does not exist", id)
			continue
		case done[id]:
			errs.addf("contactTransfer", id, "contact", "more than one transfer for this contact")
			continue
		case st.ReID == "" || st.ReID == c.ClID:
			errs.addf("contactTransfer", id, "reID", "requesting registrar must be set and differ from the sponsor %q", c.ClID)
			continue
		case st.ReDate.IsZero():
			errs.addf("contactTransfer", id, "reDate", "required")
			continue
		}
		done[id] = true
		c.Transfer = newTransferRecord(st.ReID, c.ClID, st.ReDate, r.transferWindow, time.Time{})
		c.Statuses = sortedUnique(append(slices.Clone(c.Statuses), "pendingTransfer"))
	}
}

func (r *Registry) loadMessages(errs *loadErrs, in []SnapMessage) {
	now := r.clock.Now()
	for i, sm := range in {
		if sm.ClID == "" {
			errs.addf("message", fmt.Sprintf("messages[%d]", i), "clID", "required")
			continue
		}
		if r.maxQueue > 0 && len(r.queues[sm.ClID]) >= r.maxQueue {
			errs.addf("message", fmt.Sprintf("messages[%d]", i), "clID", "poll queue for %s exceeds max-queue %d", sm.ClID, r.maxQueue)
			continue
		}
		r.enqueueLocked(sm.ClID, Message{QDate: sm.QDate, Text: sm.Text, Transfer: sm.Transfer, Pan: sm.Pan, ResData: sm.ResData, Ext: sm.Ext}, now)
	}
}

// Snapshot returns a stably ordered copy of the registry (contacts by ID, domains by Name, hosts by Name,
// pending transfers by domain, messages by clID then queue order). It takes only the read lock and never
// runs lazy expiry, so observing state cannot consume msgIDs or PRNG draws: a due-but-unapplied purge or
// auto-approval stays visible until the next command touches the registry.
func (r *Registry) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var s Snapshot
	now := r.clock.Now()
	for _, id := range slices.Sorted(maps.Keys(r.contacts)) {
		c := cloneContact(r.contacts[id])
		var csts []string
		for _, st := range c.Statuses {
			if st != "pendingTransfer" {
				csts = append(csts, st)
			}
		}
		s.Contacts = append(s.Contacts, SnapContact{
			ID: c.ID, ClID: c.ClID, CrID: c.CrID, UpID: c.UpID, CrDate: c.CrDate, UpDate: c.UpDate,
			AuthInfo: c.AuthInfo, Statuses: csts, Postal: c.Postal, Voice: c.Voice, Fax: c.Fax,
			Email: c.Email, Disclose: c.Disclose, TrDate: c.TrDate,
		})
		if c.Transfer != nil && c.Transfer.Status == TrPending {
			s.ContactTransfers = append(s.ContactTransfers, SnapContactTransfer{Contact: c.ID, ReID: c.Transfer.ReID, ReDate: c.Transfer.ReDate})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.hosts)) {
		h := cloneHost(r.hosts[name])
		s.Hosts = append(s.Hosts, SnapHost{
			Name: h.Name, ClID: h.ClID, CrID: h.CrID, UpID: h.UpID, CrDate: h.CrDate, UpDate: h.UpDate,
			Statuses: h.Statuses, Addrs: h.Addrs,
		})
	}
	for _, name := range slices.Sorted(maps.Keys(r.domains)) {
		d := r.domains[name]
		var ns []string
		for _, h := range d.NS {
			ns = append(ns, h.Name)
		}
		slices.Sort(ns)
		var nsAttr []SnapHostAttr
		for _, a := range d.NSAttr {
			sa := SnapHostAttr{Name: a.Name}
			for _, ip := range a.Addrs {
				sa.Addrs = append(sa.Addrs, ip.String())
			}
			nsAttr = append(nsAttr, sa)
		}
		var sts []string
		for _, st := range d.Statuses {
			if st != "pendingTransfer" && st != "pendingCreate" && st != "pendingRenew" && st != "pendingUpdate" {
				sts = append(sts, st)
			}
		}
		s.Domains = append(s.Domains, SnapDomain{
			Name: d.Name, ClID: d.ClID, CrID: d.CrID, UpID: d.UpID,
			CrDate: d.CrDate, UpDate: d.UpDate, ExDate: d.ExDate, TrDate: d.TrDate, DeleteAt: d.DeleteAt,
			AuthInfo: d.AuthInfo, Statuses: sts, Registrant: d.Registrant,
			Contacts: nilIfEmpty(slices.Clone(d.Contacts)), NS: ns, NSAttr: nsAttr,
			Withdrawn: d.Withdrawn, ZD: cloneBoolPtr(d.ZD),
			DS: slices.Clone(d.DS), MaxSigLife: d.MaxSigLife, RGP: cloneRGP(d.RGP),
			ScheduledDelete: d.DelDate, Quarantine: cloneQuarantine(d.Quarantine),
			Grace:        activeGrace(d.Grace, now),
			RegistryLock: d.RegistryLock, LockAdded: slices.Clone(d.LockAdded), Suspended: d.Suspended, HoldAdded: d.HoldAdded,
			Case: snapCase(d.Case),
		})
		if d.Transfer != nil && d.Transfer.Status == TrPending {
			st := SnapTransfer{
				Domain: d.Name, ReID: d.Transfer.ReID, ReDate: d.Transfer.ReDate, Months: d.Transfer.Months,
			}
			st.Ext = snapTransferExt(d.Transfer.Ext)
			st.NackReason = d.Transfer.NackReason
			s.Transfers = append(s.Transfers, st)
		}
	}
	for _, p := range r.pendingListLocked() {
		s.Pending = append(s.Pending, SnapPending{Domain: p.Domain, Kind: p.Kind, Requester: p.Requester, ClTRID: p.ClTRID, SvTRID: p.SvTRID, At: p.At})
	}
	for _, clID := range slices.Sorted(maps.Keys(r.queues)) {
		for _, m := range r.queues[clID] {
			m = cloneMessage(m)
			s.Messages = append(s.Messages, SnapMessage{
				ID: m.ID, ClID: clID, QDate: m.QDate, Text: m.Text, ResData: m.ResData, Ext: m.Ext, Transfer: m.Transfer, Pan: m.Pan,
			})
		}
	}
	return s
}

func snapCase(c *VerificationCase) *SnapCase {
	if c == nil {
		return nil
	}
	return &SnapCase{Opened: c.Opened, Deactivate: c.Deactivate, Delete: c.Delete, Held: c.Held, HoldAdded: c.HoldAdded}
}

// loadCase validates a seeded verification case.
func (r *Registry) loadCase(errs *loadErrs, name string, sd SnapDomain, st []string, pd bool) *VerificationCase {
	c := sd.Case
	if c == nil {
		return nil
	}
	ok := true
	switch {
	case pd || sd.RGP != nil || sd.Quarantine != nil:
		errs.addf("domain", name, "case", "excludes pendingDelete, rgp and quarantine")
		ok = false
	case c.Deactivate.IsZero() || c.Delete.IsZero():
		errs.addf("domain", name, "case", "deactivation and deletion are required")
		ok = false
	case !c.Delete.After(c.Deactivate):
		errs.addf("domain", name, "case", "deletion must be after deactivation")
		ok = false
	case c.HoldAdded && !c.Held:
		errs.addf("domain", name, "case", "hold_added requires held")
		ok = false
	case c.HoldAdded && !contains(st, "serverHold"):
		errs.addf("domain", name, "case", "hold_added requires serverHold in statuses")
		ok = false
	}
	if !ok {
		return nil
	}
	opened := c.Opened
	if opened.IsZero() {
		opened = r.clock.Now()
	}
	return &VerificationCase{Opened: opened, Deactivate: c.Deactivate, Delete: c.Delete, Held: c.Held, HoldAdded: c.HoldAdded}
}

func cloneQuarantine(q *QuarantineState) *QuarantineState {
	if q == nil {
		return nil
	}
	c := *q
	return &c
}

// loadQuarantine validates a seeded scheduled delete date and quarantine state.
func (r *Registry) loadQuarantine(errs *loadErrs, name string, sd SnapDomain, pd bool, deleteAt time.Time) *QuarantineState {
	if !sd.ScheduledDelete.IsZero() {
		switch {
		case !r.scheduledDelete:
			errs.addf("domain", name, "scheduledDelete", "requires scheduled delete mode")
		case pd:
			errs.addf("domain", name, "scheduledDelete", "excludes status pendingDelete")
		case sd.ScheduledDelete.After(sd.ExDate):
			errs.addf("domain", name, "scheduledDelete", "after exDate")
		}
	}
	if sd.Quarantine == nil {
		return nil
	}
	q := *sd.Quarantine
	switch {
	case r.quarantine <= 0:
		errs.addf("domain", name, "quarantine", "requires quarantine mode (--quarantine)")
		return nil
	case !pd:
		errs.addf("domain", name, "quarantine", "requires status pendingDelete")
		return nil
	case sd.RGP != nil:
		errs.addf("domain", name, "quarantine", "excludes rgp")
		return nil
	case !sd.ScheduledDelete.IsZero():
		errs.addf("domain", name, "quarantine", "excludes scheduledDelete")
		return nil
	}
	if q.Start.IsZero() {
		q.Start = deleteAt
	}
	if q.End.IsZero() {
		q.End = q.Start.Add(r.quarantine)
	}
	if q.End.Before(q.Start) {
		errs.addf("domain", name, "quarantine", "end before start")
	}
	return &q
}

func cloneRGP(g *RGPState) *RGPState {
	if g == nil {
		return nil
	}
	c := *g
	return &c
}

// activeGrace returns a copy of the windows ending after now, or nil.
func activeGrace(ws []GraceWindow, now time.Time) []GraceWindow {
	var out []GraceWindow
	for _, w := range ws {
		if w.End.After(now) {
			out = append(out, w)
		}
	}
	return out
}

func cloneBoolPtr(b *bool) *bool {
	if b == nil {
		return nil
	}
	c := *b
	return &c
}

// loadWithdraw validates and applies the seeded withdraw marker.
func (r *Registry) loadWithdraw(errs *loadErrs, name string, sd SnapDomain, d *Domain) {
	switch {
	case sd.ZD != nil && !sd.Withdrawn:
		errs.addf("domain", name, "zd", "zd requires withdrawn")
	case !sd.Withdrawn:
		return
	case r.withdrawRegistrar == "":
		errs.addf("domain", name, "withdrawn", "withdrawn requires a profile with a withdraw pseudo-registrar")
	case sd.ClID != r.withdrawRegistrar:
		errs.addf("domain", name, "withdrawn", "withdrawn requires clID %q", r.withdrawRegistrar)
	case contains(sd.Statuses, "pendingDelete") || !sd.ScheduledDelete.IsZero():
		errs.addf("domain", name, "withdrawn", "withdrawn excludes pendingDelete and a scheduled delete")
	default:
		d.Withdrawn = true
		d.ZD = cloneBoolPtr(sd.ZD)
	}
}

// loadTransferExt validates the syntax of a seeded transfer payload and converts it to stored form.
func (r *Registry) loadTransferExt(errs *loadErrs, name string, st SnapTransfer) *TransferExt {
	if st.NackReason < 0 || st.NackReason > 6 {
		errs.addf("transfer", name, "nackReason", "%d is outside 0..6", st.NackReason)
	}
	e := st.Ext
	if e == nil {
		return nil
	}
	out := &TransferExt{Registrant: e.Registrant, NSEntry: slices.Clone(e.NSEntry)}
	for _, raw := range e.NS {
		n, err := NormalizeName(raw)
		if err != nil {
			errs.add("transfer", name, "ext.ns", err)
			continue
		}
		out.NS = append(out.NS, n)
	}
	for _, a := range e.NSAttr {
		hi := HostAttrInput{Name: a.Name}
		for _, s := range a.Addrs {
			ip, err := netip.ParseAddr(strings.TrimSpace(s))
			if err != nil {
				errs.addf("transfer", name, "ext.nsAttr", "invalid IP address %q", s)
				continue
			}
			kind := "v4"
			if ip.Is6() {
				kind = "v6"
			}
			hi.Addrs = append(hi.Addrs, HostAddrInput{IP: kind, Value: s})
		}
		if _, err := NormalizeName(a.Name); err != nil {
			errs.add("transfer", name, "ext.nsAttr", err)
		}
		out.NSAttr = append(out.NSAttr, hi)
	}
	if len(e.NS) > 0 && len(e.NSAttr) > 0 {
		errs.addf("transfer", name, "ext", "ns and nsAttr are mutually exclusive")
	}
	if n := len(e.Registrant); e.Registrant != "" && (n < 3 || n > 16) {
		errs.addf("transfer", name, "ext.registrant", "length must be 3..16")
	}
	for _, c := range e.Contacts {
		if n := len(c.ID); n < 3 || n > 16 {
			errs.addf("transfer", name, "ext.contacts", "contact id %q length must be 3..16", c.ID)
		}
		if c.Type != "admin" && c.Type != "billing" && c.Type != "tech" {
			errs.addf("transfer", name, "ext.contacts", "contact type %q must be admin, billing or tech", c.Type)
		}
	}
	out.Contacts = slices.Clone(e.Contacts)
	return out
}

// snapTransferExt converts a stored payload to its snapshot form (deep copy).
func snapTransferExt(e *TransferExt) *SnapTransferExt {
	if e == nil {
		return nil
	}
	out := &SnapTransferExt{
		NS: slices.Clone(e.NS), Registrant: e.Registrant,
		Contacts: slices.Clone(e.Contacts), NSEntry: slices.Clone(e.NSEntry),
	}
	for _, a := range e.NSAttr {
		sa := SnapHostAttr{Name: a.Name}
		for _, ad := range a.Addrs {
			sa.Addrs = append(sa.Addrs, ad.Value)
		}
		out.NSAttr = append(out.NSAttr, sa)
	}
	return out
}
