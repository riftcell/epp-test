package rrisim

import (
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// Error precedence for every domain command (reused by the later commands):
// domain name syntax -> existence/state -> ownership -> contact checks ->
// nameserver checks -> predelegation.

type domainInput struct {
	Name, ACE      string
	Holders        []string
	GeneralRequest []string
	AbuseContact   []string
	Nservers       []Nserver
	DnskeyRaw      []string
}

// parseDomainName normalises the domain and its ACE form.
func parseDomainName(q Request) (name, ace string, fail *Response) {
	raw := q.first("domain")
	if raw == "" {
		f := Failure(CodeDomainMissing)
		return "", "", &f
	}
	bad := func() (string, string, *Response) {
		f := Failure(CodeDomainBad, raw)
		return "", "", &f
	}
	name = normName(raw)
	if !strings.HasSuffix(name, ".de") {
		return bad()
	}
	token := strings.TrimSuffix(name, ".de")
	if n := utf8.RuneCountInString(token); n < 4 || n > 66 || strings.ContainsAny(token, ". ") ||
		strings.HasPrefix(token, "-") || strings.HasSuffix(token, "-") {
		return bad()
	}
	a, err := idna.Lookup.ToASCII(name)
	if err != nil {
		return bad()
	}
	ace = a
	if given := q.first("domain-ace"); given != "" && normName(given) != ace {
		f := Failure(CodeDomainAceMismatch, raw)
		return "", "", &f
	}
	return name, ace, nil
}

// parseNservers splits each "nserver" value into host and addresses.
func parseNservers(q Request) []Nserver {
	var out []Nserver
	for _, v := range q.all("nserver") {
		p := strings.Fields(v)
		if len(p) == 0 {
			continue
		}
		out = append(out, Nserver{Host: normName(p[0]), Addrs: p[1:]})
	}
	return out
}

func inputFrom(q Request, name, ace string) domainInput {
	return domainInput{
		Name: name, ACE: ace,
		Holders:        nonEmpty(q.all("holder")),
		GeneralRequest: nonEmpty(q.all("generalrequest")),
		AbuseContact:   nonEmpty(q.all("abusecontact")),
		Nservers:       parseNservers(q),
		DnskeyRaw:      nonEmpty(q.all("dnskey")),
	}
}

// validateData checks holders, contacts and nameservers; caller holds the lock.
func (r *Registry) validateData(regAcc string, in domainInput, name string, requireHolder bool) *Response {
	fail := func(c Code, extra ...string) *Response { f := Failure(c, extra...); return &f }
	if requireHolder && len(in.Holders) == 0 {
		return fail(CodeMockNoHolder)
	}
	if len(in.Holders) > 5 {
		return fail(CodeMockHolderTooMany)
	}
	if f := r.resolveContacts(regAcc, in); f != nil {
		return f
	}
	if f := validateNservers(name, in.Nservers); f != nil {
		return f
	}
	if _, c := ParseDnskeys(in.DnskeyRaw); c != nil {
		return fail(*c)
	}
	return nil
}

// dnskeys returns the normalised keys; call only after validateData passed.
func (in domainInput) dnskeys() []string {
	k, _ := ParseDnskeys(in.DnskeyRaw)
	return k
}

func validateNservers(name string, ns []Nserver) *Response {
	fail := func(c Code, extra ...string) *Response { f := Failure(c, extra...); return &f }
	if len(ns) < 2 || len(ns) > 13 {
		return fail(CodeNserverRange)
	}
	seen := map[string]bool{}
	for _, n := range ns {
		if seen[n.Host] {
			return fail(CodeNserverDup, n.Host)
		}
		seen[n.Host] = true
	}
	for _, n := range ns {
		if (n.Host == name || strings.HasSuffix(n.Host, "."+name)) && len(n.Addrs) == 0 {
			return fail(CodeGlueMissing, n.Host)
		}
	}
	return nil
}

// resolveContacts checks existence, ownership, role type, then duplicates.
func (r *Registry) resolveContacts(regAcc string, in domainInput) *Response {
	fail := func(c Code, extra ...string) *Response { f := Failure(c, extra...); return &f }
	type role struct {
		handles []string
		okType  func(string) bool
	}
	person := func(t string) bool { return t == TypePerson || t == TypeOrg }
	req := func(t string) bool { return t == TypeRequest }
	roles := []role{{in.Holders, person}, {in.GeneralRequest, req}, {in.AbuseContact, req}}
	for _, ro := range roles {
		for _, h := range ro.handles {
			if _, ok := r.contacts[h]; !ok {
				return fail(CodeContactNotExist, h)
			}
		}
	}
	for _, ro := range roles {
		for _, h := range ro.handles {
			if r.contacts[h].Owner != regAcc {
				return fail(CodeContactOtherProvider, h)
			}
		}
	}
	for _, ro := range roles {
		for _, h := range ro.handles {
			if !ro.okType(r.contacts[h].Type) {
				return fail(CodeContactWrongType, h)
			}
		}
	}
	for _, ro := range roles {
		seen := map[string]bool{}
		for _, h := range ro.handles {
			if seen[h] {
				return fail(CodeContactDupRole, h)
			}
			seen[h] = true
		}
	}
	if len(in.GeneralRequest) > 1 {
		return fail(CodeContactTooMany, "generalrequest")
	}
	if len(in.AbuseContact) > 1 {
		return fail(CodeContactTooMany, "abusecontact")
	}
	return nil
}

func (r *Registry) predelegationFails(name string, ns []Nserver) bool {
	if r.policy.failsDomain(name) {
		return true
	}
	for _, n := range ns {
		if r.policy.failsNS(n.Host) {
			return true
		}
	}
	return false
}

func (r *Registry) statusFor(name string, ns []Nserver, now time.Time) (string, time.Time) {
	if r.predelegationFails(name, ns) {
		return StatusFailed, now.Add(r.cfg.FailedWindow)
	}
	return StatusConnect, time.Time{}
}

// DomainCreate handles CREATE for object domain.
func (r *Registry) DomainCreate(q Request) Response {
	return withCTID(q, r.domainCreate(q))
}

func (r *Registry) domainCreate(q Request) Response {
	name, ace, f := parseDomainName(q)
	if f != nil {
		return *f
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	if d, ok := r.domains[name]; ok {
		if d.Status == StatusRedemption {
			return Failure(CodeInRedemption, name)
		}
		return Failure(CodeDomainExists, name)
	}
	in := inputFrom(q, name, ace)
	if f := r.validateData(q.RegAcc, in, name, true); f != nil {
		return *f
	}
	status, deadline := r.statusFor(name, in.Nservers, now)
	d := &Domain{
		Name: name, ACE: ace, Sponsor: q.RegAcc,
		Holders: in.Holders, Nservers: in.Nservers,
		Status: status, Created: now, Changed: now,
		FailedDeadline: deadline, WasFailed: status == StatusFailed,
		Dnskeys: in.dnskeys(),
	}
	if len(in.GeneralRequest) > 0 {
		d.GeneralRequest = in.GeneralRequest[0]
	}
	if len(in.AbuseContact) > 0 {
		d.AbuseContact = in.AbuseContact[0]
	}
	r.domains[name] = d
	resp := Response{Result: "success"}
	resp.Messages = statusMessages(status, now)
	resp.Messages = append(resp.Messages, dnskeyMsgs(d.Dnskeys)...)
	r.testInfo(&resp)
	return resp
}
