package rrisim

import (
	"crypto/subtle"
	"strings"
	"time"
)

// All times are RFC 3339 UTC derived from the virtual clock, never wall time.
func ts(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func notExpired(exp, now time.Time) bool { return exp.IsZero() || now.Before(exp) }

// DomainCheck handles CHECK for object domain (any caller).
func (r *Registry) DomainCheck(q Request) Response {
	name, ace, f := parseDomainName(q)
	if f != nil {
		if q.first("domain") != "" && f.Messages[0].Code == CodeDomainBad {
			return withCTID(q, Response{Result: "success", Fields: []KV{
				{"Domain", Sanitize(q.first("domain"))}, {"Status", StatusInvalid}}})
		}
		return withCTID(q, *f)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settleLocked(r.Now())
	fields := []KV{{"Domain", name}, {"Domain-Ace", ace}}
	d, ok := r.domains[name]
	if !ok {
		return withCTID(q, Response{Result: "success", Fields: append(fields, KV{"Status", StatusFree})})
	}
	fields = append(fields, KV{"Status", d.Status}, KV{"RegAccId", d.Sponsor},
		KV{"RegAccName", d.Sponsor}, KV{"Changed", ts(d.Changed)})
	if q.RegAcc == d.Sponsor {
		if d.AuthInfo1 != nil && !d.AuthInfo1.Expires.IsZero() {
			fields = append(fields, KV{"AuthInfo1", ts(d.AuthInfo1.Expires)})
		}
		if d.AuthInfo2 != nil && !d.AuthInfo2.Expires.IsZero() {
			fields = append(fields, KV{"AuthInfo2", ts(d.AuthInfo2.Expires)})
		}
	} else if d.AuthInfo1 != nil || d.AuthInfo2 != nil {
		fields = append(fields, KV{"AuthInfo", "true"})
	}
	return withCTID(q, Response{Result: "success", Fields: fields})
}

func ctEq(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// DomainInfo handles INFO for object domain; the view depends on the caller.
func (r *Registry) DomainInfo(q Request) Response {
	return withCTID(q, r.domainInfo(q))
}

func (r *Registry) domainInfo(q Request) Response {
	name, ace, f := parseDomainName(q)
	if f != nil {
		return *f
	}
	full := true
	if v, ok := q.Fields["recursive"]; ok && len(v) > 0 {
		switch strings.ToLower(strings.TrimSpace(v[0])) {
		case "true":
		case "false":
			full = false
		default:
			return Failure(CodeRecursiveBad, v[0])
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return Failure(CodeDomainNotExist, name)
	}
	sponsor := q.RegAcc == d.Sponsor
	showData := sponsor
	if !sponsor {
		if auth := q.first("authinfo"); auth != "" {
			if _, ok := matchAuthInfo(d, auth, now); ok {
				showData = true
			}
		}
	}
	resp := Response{Result: "success"}
	fields := []KV{{"Domain", name}, {"Domain-Ace", ace}}
	if sponsor {
		for _, n := range d.Nservers {
			fields = append(fields, KV{"Nserver", strings.Join(append([]string{n.Host}, n.Addrs...), " ")})
		}
		for _, k := range d.Dnskeys {
			fields = append(fields, KV{"Dnskey", k})
		}
	}
	fields = append(fields, KV{"Status", d.Status}, KV{"RegAccId", d.Sponsor}, KV{"RegAccName", d.Sponsor})
	if sponsor {
		fields = append(fields, KV{"Changed", ts(d.Changed)}, KV{"RegistrationDate", ts(d.Created)})
	}
	resp.Fields = fields
	block := func(header, handle string) {
		b := Block{Header: header}
		if c := r.contacts[handle]; c != nil && showData && full {
			b.Fields = contactFields(c, sponsor, false)
		}
		resp.Blocks = append(resp.Blocks, b)
		if c := r.contacts[handle]; c != nil && showData && full && sponsor {
			resp.Blocks = append(resp.Blocks, verificationBlocks(c)...)
		}
	}
	for _, h := range d.Holders {
		block("Holder", h)
	}
	if d.GeneralRequest != "" {
		block("General Request", d.GeneralRequest)
	}
	if d.AbuseContact != "" {
		block("Abuse Contact", d.AbuseContact)
	}
	return resp
}
