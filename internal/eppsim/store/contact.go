package store

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var e164Re = regexp.MustCompile(`^\+[0-9]{1,3}\.[0-9]{1,14}$`)

// ContactCreate is the store-level input for CreateContact.
type ContactCreate struct {
	ID       string
	Postal   []PostalInfoInput
	Voice    *Phone
	Fax      *Phone
	Email    *string // nil = element absent
	AuthInfo *string // nil = authInfo or pw absent
	Disclose *DiscloseInput
	// Verification is a nicat profile report; ReceivedDate and ClID are overwritten by the store.
	Verification *VerificationReport
	// AutoID, when set, makes the store generate the contact id (in.ID is ignored). Set by profile hooks only.
	AutoID *AutoIDSpec
	// AllowEmptyAuthInfo accepts an empty pw and stores no authInfo. Set by profile hooks only.
	AllowEmptyAuthInfo bool
}

// AutoIDSpec describes a generated contact handle: Len characters drawn from Alphabet, then Suffix.
type AutoIDSpec struct {
	Len      int
	Suffix   string
	Alphabet string
}

// PostalInfoInput is one postalInfo block as sent.
type PostalInfoInput struct {
	Type      string
	Name, Org *string
	Addr      *AddrInput
}

// AddrInput is a postal address as sent.
type AddrInput struct {
	Street           []string
	City, SP, PC, CC *string
}

// DiscloseInput is a disclose block as sent.
type DiscloseInput struct {
	Flag     string
	Elements []DiscloseElement
}

// ContactUpdate is the store-level input for UpdateContact.
type ContactUpdate struct {
	ID                   string
	AddStatus, RemStatus []string
	Chg                  *ContactChange
	// Verification is a nicat profile report; ReceivedDate and ClID are overwritten by the store.
	Verification *VerificationReport
}

// ContactChange carries the chg block of a contact update.
type ContactChange struct {
	Postal   []PostalInfoChange
	Voice    *PhoneChange // nil = untouched
	Fax      *PhoneChange
	Email    *string
	AuthInfo *string
	Disclose *DiscloseInput
	// AllowEmptyAuthInfo accepts an empty pw, clearing the stored authInfo. Set by profile hooks only.
	AllowEmptyAuthInfo bool
}

// PostalInfoChange is one postalInfo entry of a chg block.
type PostalInfoChange = PostalInfoInput

// PhoneChange replaces or (Clear) removes a phone number.
type PhoneChange struct {
	Phone Phone
	Clear bool
}

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func validCC(cc string) bool {
	if len(cc) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		c := cc[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

func validContactID(id string) error {
	if id == "" {
		return errf(KindMissing, "contact:id", "contact id is required")
	}
	if n := utf8.RuneCountInString(id); n < 3 || n > 16 {
		return errf(KindSyntax, id, "contact id must be 3 to 16 characters")
	}
	return nil
}

// checkPostalEntry validates one stored-form postal block.
func checkPostalEntry(p PostalInfo) error {
	if p.Name == "" {
		return errf(KindMissing, "contact:name", "postalInfo name is required")
	}
	if p.Addr.City == "" {
		return errf(KindMissing, "contact:city", "addr city is required")
	}
	if p.Addr.CC == "" {
		return errf(KindMissing, "contact:cc", "addr cc is required")
	}
	if !validCC(p.Addr.CC) {
		return errf(KindSyntax, p.Addr.CC, "cc must be a two-letter country code")
	}
	return nil
}

func checkPostalType(t string) error {
	if t != "int" && t != "loc" {
		return errf(KindCommandSyntax, "contact:postalInfo", `postalInfo type must be "int" or "loc"`)
	}
	return nil
}

func buildPostal(in PostalInfoInput) (PostalInfo, error) {
	if err := checkPostalType(in.Type); err != nil {
		return PostalInfo{}, err
	}
	p := PostalInfo{Type: in.Type, Name: strVal(in.Name), Org: strVal(in.Org)}
	if p.Name == "" {
		return PostalInfo{}, errf(KindMissing, "contact:name", "postalInfo name is required")
	}
	if in.Addr == nil {
		return PostalInfo{}, errf(KindMissing, "contact:addr", "postalInfo addr is required")
	}
	p.Addr = buildAddr(in.Addr)
	if err := checkPostalEntry(p); err != nil {
		return PostalInfo{}, err
	}
	return p, nil
}

func buildAddr(a *AddrInput) Addr {
	return Addr{Street: slices.Clone(a.Street), City: strVal(a.City), SP: strVal(a.SP), PC: strVal(a.PC), CC: strVal(a.CC)}
}

func checkPostalSet(postal []PostalInfo) error {
	if len(postal) > 2 || (len(postal) == 2 && postal[0].Type == postal[1].Type) {
		return errf(KindPolicy, "contact:postalInfo", "at most one int and one loc postalInfo")
	}
	return nil
}

func sortPostal(postal []PostalInfo) {
	slices.SortStableFunc(postal, func(a, b PostalInfo) int { return strings.Compare(a.Type, b.Type) })
}

func checkPhone(p *Phone, reason string) error {
	if p != nil && !e164Re.MatchString(p.Number) {
		return errf(KindSyntax, p.Number, reason)
	}
	return nil
}

func checkEmail(e string) error {
	if e == "" {
		return errf(KindMissing, "contact:email", "email is required")
	}
	if !strings.Contains(e, "@") {
		return errf(KindSyntax, e, "email must contain @")
	}
	return nil
}

func buildDisclose(in *DiscloseInput) (*Disclose, error) {
	var flag bool
	switch in.Flag {
	case "1", "true":
		flag = true
	case "0", "false":
	default:
		return nil, errf(KindSyntax, in.Flag, "disclose flag must be 0, 1, false or true")
	}
	for _, e := range in.Elements {
		switch e.Local {
		case "name", "org", "addr":
			if e.Type != "" && e.Type != "int" && e.Type != "loc" {
				return nil, errf(KindSyntax, e.Type, "disclose type must be int or loc")
			}
		case "voice", "fax", "email":
			if e.Type != "" {
				return nil, errf(KindSyntax, e.Type, "disclose type is not allowed on this element")
			}
		default:
			return nil, errf(KindSyntax, e.Local, "unknown disclose element")
		}
	}
	return &Disclose{Flag: flag, Elements: slices.Clone(in.Elements)}, nil
}

// CreateContact validates and stores a contact.
func (r *Registry) CreateContact(clID string, in ContactCreate) (Contact, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if err := validContactID(in.ID); err != nil {
		return Contact{}, err
	}
	if len(in.Postal) == 0 {
		return Contact{}, errf(KindMissing, "contact:postalInfo", "at least one postalInfo is required")
	}
	postal := make([]PostalInfo, 0, len(in.Postal))
	for _, pi := range in.Postal {
		p, err := buildPostal(pi)
		if err != nil {
			return Contact{}, err
		}
		postal = append(postal, p)
	}
	if err := checkPostalSet(postal); err != nil {
		return Contact{}, err
	}
	if err := checkPhone(in.Voice, "voice must be e164 (+CC.number)"); err != nil {
		return Contact{}, err
	}
	if err := checkPhone(in.Fax, "fax must be e164 (+CC.number)"); err != nil {
		return Contact{}, err
	}
	if err := checkEmail(strVal(in.Email)); err != nil {
		return Contact{}, err
	}
	if strVal(in.AuthInfo) == "" && !in.AllowEmptyAuthInfo {
		return Contact{}, errf(KindMissing, "contact:authInfo", "authInfo pw is required")
	}
	var disc *Disclose
	if in.Disclose != nil {
		d, err := buildDisclose(in.Disclose)
		if err != nil {
			return Contact{}, err
		}
		disc = d
	}
	if in.AutoID != nil {
		if err := r.checkLimit(); err != nil {
			return Contact{}, err
		}
		in.ID = r.generateContactID(*in.AutoID)
		if err := validContactID(in.ID); err != nil {
			return Contact{}, err
		}
	}
	if _, ok := r.contacts[in.ID]; ok {
		return Contact{}, errf(KindExists, in.ID, "contact already exists")
	}
	if err := r.checkLimit(); err != nil {
		return Contact{}, err
	}
	r.nextContact++
	sortPostal(postal)
	c := &Contact{
		ID: in.ID, ROID: fmt.Sprintf("C%d-MOCK", r.nextContact),
		Postal: postal, Email: strVal(in.Email), AuthInfo: strVal(in.AuthInfo), Disclose: disc,
		ClID: clID, CrID: clID, CrDate: now,
	}
	if in.Voice != nil {
		v := *in.Voice
		c.Voice = &v
	}
	if in.Fax != nil {
		f := *in.Fax
		c.Fax = &f
	}
	// Seeds and Reset carry no reports: Verification stays nil after Load.
	c.Verification = storeVerification(in.Verification, clID, now)
	r.contacts[in.ID] = c
	return cloneContact(c), nil
}

// generateContactID draws a handle that is not yet in use. A collision is redrawn; after 100 draws a counter replaces
// the tail so the create never refuses. Caller holds r.mu.
func (r *Registry) generateContactID(a AutoIDSpec) string {
	alpha := []rune(a.Alphabet)
	draw := func() string {
		b := make([]rune, a.Len)
		for i := range b {
			b[i] = alpha[r.rng.IntN(len(alpha))]
		}
		return string(b) + a.Suffix
	}
	for range 100 {
		if id := draw(); r.contacts[id] == nil {
			return id
		}
	}
	for n := 0; ; n++ {
		tail := fmt.Sprintf("%d", n)
		base := []rune(draw())
		if len(tail) > a.Len {
			tail = tail[len(tail)-a.Len:]
		}
		copy(base[a.Len-len(tail):a.Len], []rune(tail))
		if id := string(base); r.contacts[id] == nil {
			return id
		}
	}
}

// CheckContacts reports availability for each distinct id, in first-seen order.
func (r *Registry) CheckContacts(ids []string) []CheckResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	var out []CheckResult
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		switch n := utf8.RuneCountInString(id); {
		case n < 3 || n > 16:
			out = append(out, CheckResult{Name: id, Reason: "invalid id"})
		case r.contacts[id] != nil:
			out = append(out, CheckResult{Name: id, Reason: "In use"})
		default:
			out = append(out, CheckResult{Name: id, Avail: true})
		}
	}
	return out
}

// InfoContact returns a contact; withAuth reports whether authInfo and disclose are included.
func (r *Registry) InfoContact(clID, id string, authInfo *string) (Contact, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	c, ok := r.contacts[id]
	if !ok {
		return Contact{}, false, errf(KindNotFound, id, "contact does not exist")
	}
	out := cloneContact(c)
	out.Linked = r.contactLinked(c.ID)
	out.Case = r.contactCase(c.ID)
	if c.ClID == clID {
		return out, true, nil
	}
	if authInfo == nil {
		out.AuthInfo = ""
		out.Disclose = nil
		return out, false, nil
	}
	if c.AuthInfo == "" || *authInfo != c.AuthInfo {
		return Contact{}, false, errf(KindAuthInfo, "contact:authInfo", "invalid authorization information")
	}
	return out, true, nil
}

func chgEmpty(c *ContactChange) bool {
	return c == nil || (len(c.Postal) == 0 && c.Voice == nil && c.Fax == nil && c.Email == nil && c.AuthInfo == nil && c.Disclose == nil)
}

func mergePostal(postal []PostalInfo, changes []PostalInfoChange) ([]PostalInfo, error) {
	for _, ch := range changes {
		if err := checkPostalType(ch.Type); err != nil {
			return nil, err
		}
		idx := slices.IndexFunc(postal, func(p PostalInfo) bool { return p.Type == ch.Type })
		if idx < 0 {
			p, err := buildPostal(ch)
			if err != nil {
				return nil, err
			}
			postal = append(postal, p)
			continue
		}
		p := &postal[idx]
		if ch.Name != nil {
			p.Name = *ch.Name
		}
		if ch.Org != nil {
			p.Org = *ch.Org
		}
		if ch.Addr != nil {
			p.Addr = buildAddr(ch.Addr)
		}
	}
	for _, p := range postal {
		if err := checkPostalEntry(p); err != nil {
			return nil, err
		}
	}
	if err := checkPostalSet(postal); err != nil {
		return nil, err
	}
	sortPostal(postal)
	return postal, nil
}

func applyPhone(cur *Phone, ch *PhoneChange, reason string) (*Phone, error) {
	if ch == nil {
		return cur, nil
	}
	var out *Phone
	if !ch.Clear {
		p := ch.Phone
		if err := checkPhone(&p, reason); err != nil {
			return nil, err
		}
		out = &p
	}
	return out, nil
}

// UpdateContact applies add/rem/chg atomically; nothing is stored on error.
func (r *Registry) UpdateContact(clID string, in ContactUpdate) (Contact, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	cur, ok := r.contacts[in.ID]
	if !ok {
		return Contact{}, errf(KindNotFound, in.ID, "contact does not exist")
	}
	if cur.ClID != clID {
		return Contact{}, errf(KindNotSponsor, in.ID, "only the sponsoring registrar may update this contact")
	}
	if err := checkProhibited(cur.Statuses, OpUpdate, in.RemStatus); err != nil {
		return Contact{}, err
	}
	if len(in.AddStatus) == 0 && len(in.RemStatus) == 0 && chgEmpty(in.Chg) && in.Verification == nil {
		return Contact{}, errf(KindMissing, "contact:chg", "update needs at least one of add, rem or chg")
	}
	c := cloneContact(cur)
	st, err := applyStatusChange(c.Statuses, in.AddStatus, in.RemStatus, ContactClientStatuses)
	if err != nil {
		return Contact{}, err
	}
	c.Statuses = st
	if ch := in.Chg; ch != nil {
		if c.Postal, err = mergePostal(c.Postal, ch.Postal); err != nil {
			return Contact{}, err
		}
		if c.Voice, err = applyPhone(c.Voice, ch.Voice, "voice must be e164 (+CC.number)"); err != nil {
			return Contact{}, err
		}
		if c.Fax, err = applyPhone(c.Fax, ch.Fax, "fax must be e164 (+CC.number)"); err != nil {
			return Contact{}, err
		}
		if ch.Email != nil {
			if err := checkEmail(*ch.Email); err != nil {
				return Contact{}, err
			}
			c.Email = *ch.Email
		}
		if ch.AuthInfo != nil {
			if *ch.AuthInfo == "" && !ch.AllowEmptyAuthInfo {
				return Contact{}, errf(KindMissing, "contact:authInfo", "authInfo pw is required")
			}
			c.AuthInfo = *ch.AuthInfo
		}
		if ch.Disclose != nil {
			if c.Disclose, err = buildDisclose(ch.Disclose); err != nil {
				return Contact{}, err
			}
		}
	}
	if in.Verification != nil {
		c.Verification = storeVerification(in.Verification, clID, now)
		if c.Verification.Result == "success" {
			r.closeRegistrantCasesLocked(in.ID, now)
		}
	}
	c.UpID = clID
	c.UpDate = now
	r.contacts[in.ID] = &c
	out := cloneContact(&c)
	out.Linked = r.contactLinked(in.ID)
	return out, nil
}

// DeleteContact removes a contact owned by clID.
func (r *Registry) DeleteContact(clID, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	c, ok := r.contacts[id]
	if !ok {
		return errf(KindNotFound, id, "contact does not exist")
	}
	if c.ClID != clID {
		return errf(KindNotSponsor, id, "only the sponsoring registrar may delete this contact")
	}
	if err := checkProhibited(c.Statuses, OpDelete, nil); err != nil {
		return err
	}
	if d := firstRef(r.contactRefs[id]); d != "" {
		return errf(KindAssociation, d, "contact is linked to domain "+d)
	}
	r.deleteContactLocked(id)
	return nil
}

// storeVerification copies a submitted report and stamps the server-set fields; nil in gives nil.
func storeVerification(in *VerificationReport, clID string, now time.Time) *VerificationReport {
	if in == nil {
		return nil
	}
	v := *in
	v.ReceivedDate = now
	v.ClID = clID
	return &v
}
