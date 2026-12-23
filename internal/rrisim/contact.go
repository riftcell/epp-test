package rrisim

import (
	"regexp"
	"strings"
)

var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// ContactCreate handles CREATE for object contact.
func (r *Registry) ContactCreate(q Request) Response {
	return withCTID(q, r.contactCreate(q))
}

func (r *Registry) contactCreate(q Request) Response {
	handle := q.first("handle")
	if handle == "" {
		return Failure(CodeBadKV, "handle")
	}
	if IsDenicRegAcc(q.RegAcc) {
		if acc, _, ok := ParseHandle(handle); !ok || acc != q.RegAcc {
			return Failure(CodeMockHandlePrefix, handle)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	if _, ok := r.contacts[handle]; ok {
		return Failure(CodeMockHandleExists, handle)
	}
	types := q.all("type")
	if len(types) != 1 {
		return Failure(CodeContactTypeOnce, handle)
	}
	typ := strings.ToUpper(strings.TrimSpace(types[0]))
	if typ != TypePerson && typ != TypeOrg && typ != TypeRequest {
		return Failure(CodeContactTypeBad, handle)
	}
	c := &Contact{
		Handle: handle, Owner: q.RegAcc, Type: typ, Changed: now,
		Organisation: q.first("organisation"), Phone: q.first("phone"),
		PostalCode: q.first("postalcode"), City: q.first("city"),
		CountryCode: q.first("countrycode"), Name: q.first("name"),
		URITemplate: q.first("uri-template"),
	}
	c.Address = nonEmpty(q.all("address"))
	c.Email = nonEmpty(q.all("email"))
	if typ != TypeRequest {
		switch {
		case c.Name == "":
			return Failure(CodeContactNameMissing, handle)
		case c.PostalCode == "":
			return Failure(CodeContactPostalMissing, handle)
		case c.City == "":
			return Failure(CodeContactCityMissing, handle)
		case c.CountryCode == "":
			return Failure(CodeContactCountryMissing, handle)
		case !countryRe.MatchString(c.CountryCode):
			return Failure(CodeContactCountryBad, handle)
		case len(c.Email) == 0:
			return Failure(CodeContactEmailBad, handle)
		}
		for _, e := range c.Email {
			if !strings.Contains(e, "@") {
				return Failure(CodeContactEmailBad, handle)
			}
		}
	}
	r.contacts[handle] = c
	return Response{Result: "success"}
}

func nonEmpty(in []string) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ContactCheck handles CHECK for object contact.
func (r *Registry) ContactCheck(q Request) Response {
	handle := q.first("handle")
	if handle == "" {
		return withCTID(q, Failure(CodeBadKV, "handle"))
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	status := "free"
	if _, _, ok := ParseHandle(handle); !ok {
		status = StatusInvalid
	} else if _, ok := r.contacts[handle]; ok {
		status = "exists"
	}
	return withCTID(q, Response{Result: "success", Fields: []KV{
		{"Handle", Sanitize(handle)}, {"Status", status}}})
}

// ContactInfo handles INFO for object contact.
func (r *Registry) ContactInfo(q Request) Response {
	handle := q.first("handle")
	if handle == "" {
		return withCTID(q, Failure(CodeBadKV, "handle"))
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.contacts[handle]
	if !ok {
		return withCTID(q, Failure(CodeContactNotExist, handle))
	}
	if c.Owner != q.RegAcc {
		return withCTID(q, Response{Result: "success", Fields: []KV{
			{"Handle", Sanitize(c.Handle)}, {"Type", c.Type}}})
	}
	return withCTID(q, Response{Result: "success", Fields: contactFields(c, true, true),
		Blocks: verificationBlocks(c)})
}

func add(f []KV, k, v string) []KV {
	if v == "" {
		return f
	}
	return append(f, KV{k, Sanitize(v)})
}

// contactFields renders contact data; infoOrder selects the standalone INFO
// field order (PostalCode before City, plus Phone) over the holder-block order.
func contactFields(c *Contact, handle, infoOrder bool) []KV {
	var f []KV
	if handle {
		f = add(f, "Handle", c.Handle)
	}
	f = add(f, "Type", c.Type)
	f = add(f, "Name", c.Name)
	f = add(f, "Organisation", c.Organisation)
	for _, a := range c.Address {
		f = add(f, "Address", a)
	}
	if infoOrder {
		f = add(f, "PostalCode", c.PostalCode)
		f = add(f, "City", c.City)
	} else {
		f = add(f, "City", c.City)
		f = add(f, "PostalCode", c.PostalCode)
	}
	f = add(f, "CountryCode", c.CountryCode)
	for _, e := range c.Email {
		f = add(f, "Email", e)
	}
	if infoOrder {
		f = add(f, "Phone", c.Phone)
	}
	return add(f, "Changed", c.Changed.UTC().Format("2006-01-02T15:04:05Z"))
}

// verificationTimestampLayout matches go-rriclient's
// VerificationInformationTimestampFormat.
const verificationTimestampLayout = "2006-01-02T15:04:05-07:00"

// verificationBlocks renders seeded NIS 2 verification records as
// [VerificationInformation] entities. Placement in INFO is an assumption
// (LOW confidence, ledgered). Values are static: no clock-driven changes.
func verificationBlocks(c *Contact) []Block {
	var out []Block
	for _, v := range c.Verification {
		b := Block{Header: "VerificationInformation"}
		for _, cl := range v.Claims {
			b.Fields = append(b.Fields, KV{"verifiedclaim", cl})
		}
		b.Fields = append(b.Fields,
			KV{"verificationresult", v.Result},
			KV{"verificationreference", v.Reference},
			KV{"verificationtimestamp", v.Timestamp.UTC().Format(verificationTimestampLayout)},
			KV{"verificationevidence", v.Evidence},
			KV{"verificationmethod", v.Method},
			KV{"trustframework", v.TrustFramework})
		out = append(out, b)
	}
	return out
}
