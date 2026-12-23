//go:build unit

package rrisim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedContacts(t *testing.T, r *Registry) {
	t.Helper()
	require.Equal(t, "success", r.ContactCreate(person(acc+"-P1")).Result)
	require.Equal(t, "success", r.ContactCreate(mkReq(acc, "handle", acc+"-R1", "type", "REQUEST")).Result)
	require.Equal(t, "success", r.ContactCreate(mkReq("DENIC-9", "handle", "DENIC-9-P1", "type", "PERSON",
		"name", "N", "postalcode", "1", "city", "c", "countrycode", "DE", "email", "a@b.de")).Result)
}

func create(domain string, extra ...string) Request {
	kv := append([]string{"domain", domain, "holder", acc + "-P1", "nserver", "ns1.example.net", "nserver", "ns2.example.net"}, extra...)
	return mkReq(acc, kv...)
}

func TestDomainCreateOK(t *testing.T) {
	r := newReg(t, Policy{})
	seedContacts(t, r)
	resp := r.DomainCreate(create("Example.de"))
	assert.Equal(t, "success", resp.Result)
	assert.Equal(t, CodeStatusConnect.ID, firstCode(resp))
	d := r.domains["example.de"]
	require.NotNil(t, d)
	assert.Equal(t, StatusConnect, d.Status)
	assert.Equal(t, r.Now(), d.Created)
	assert.Equal(t, CodeDomainExists.ID, firstCode(r.DomainCreate(create("example.de"))))
	r.domains["example.de"].Status = StatusRedemption
	r.domains["example.de"].RedemptionEnd = r.Now().Add(DefaultRedemption)
	assert.Equal(t, CodeInRedemption.ID, firstCode(r.DomainCreate(create("example.de"))))
}

func TestDomainCreateTestEnv(t *testing.T) {
	r := newReg(t, Policy{})
	r.cfg.TestPlatformInfo = true
	seedContacts(t, r)
	resp := r.DomainCreate(create("example.de"))
	require.Len(t, resp.Messages, 2)
	assert.Equal(t, CodeTestEnv.ID, resp.Messages[1].Code.ID)
}

func TestDomainCreateErrors(t *testing.T) {
	r := newReg(t, Policy{})
	seedContacts(t, r)
	mk := func(mod func(Request) Request) Request { return mod(create("example.de")) }
	ns := func(vals ...string) func(Request) Request {
		return func(q Request) Request { q.Fields["nserver"] = vals; return q }
	}
	many := make([]string, 14)
	for i := range many {
		many[i] = "ns" + string(rune('a'+i)) + ".example.net"
	}
	set := func(k string, v ...string) func(Request) Request {
		return func(q Request) Request { q.Fields[k] = v; return q }
	}
	cases := []struct {
		name string
		q    Request
		want Code
	}{
		{"ns0", mk(ns()), CodeNserverRange},
		{"ns1", mk(ns("a.example.net")), CodeNserverRange},
		{"ns14", mk(ns(many...)), CodeNserverRange},
		{"dup", mk(ns("a.example.net", "A.example.net")), CodeNserverDup},
		{"glue", mk(ns("ns1.example.de", "b.example.net")), CodeGlueMissing},
		{"no holder", mk(set("holder")), CodeMockNoHolder},
		{"6 holders", mk(set("holder", "1", "2", "3", "4", "5", "6")), CodeMockHolderTooMany},
		{"dup holder", mk(set("holder", acc+"-P1", acc+"-P1")), CodeContactDupRole},
		{"unknown", mk(set("holder", acc+"-XX")), CodeContactNotExist},
		{"foreign", mk(set("holder", "DENIC-9-P1")), CodeContactOtherProvider},
		{"holder request", mk(set("holder", acc+"-R1")), CodeContactWrongType},
		{"gr person", mk(set("generalrequest", acc+"-P1")), CodeContactWrongType},
		{"abuse person", mk(set("abusecontact", acc+"-P1")), CodeContactWrongType},
		{"two gr", mk(set("generalrequest", acc+"-R1", acc+"-R1")), CodeContactDupRole},
		{"not de", create("example.com"), CodeDomainBad},
		{"short", create("abc.de"), CodeDomainBad},
		{"missing", mk(set("domain")), CodeDomainMissing},
		{"ace", mk(set("domain-ace", "other.de")), CodeDomainAceMismatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want.ID, firstCode(r.DomainCreate(c.q)))
			assert.Empty(t, r.domains, "nothing stored")
		})
	}
	// glue present, optional roles absent
	ok := mk(ns("ns1.example.de 192.0.2.1", "b.example.net"))
	assert.Equal(t, "success", r.DomainCreate(ok).Result)
}

func TestDomainCreateTooManyRole(t *testing.T) {
	r := newReg(t, Policy{})
	seedContacts(t, r)
	require.Equal(t, "success", r.ContactCreate(mkReq(acc, "handle", acc+"-R2", "type", "REQUEST")).Result)
	q := create("example.de")
	q.Fields["generalrequest"] = []string{acc + "-R1", acc + "-R2"}
	assert.Equal(t, CodeContactTooMany.ID, firstCode(r.DomainCreate(q)))
}

func TestDomainCreatePredelegation(t *testing.T) {
	r := newReg(t, Policy{FailingNameservers: []string{"ns2.example.net"}, FailingDomains: []string{"badone.de"}})
	seedContacts(t, r)
	resp := r.DomainCreate(create("example.de"))
	assert.Equal(t, "success", resp.Result)
	assert.Equal(t, CodePredelegationFailed.ID, firstCode(resp))
	assert.Len(t, resp.Messages, 1)
	d := r.domains["example.de"]
	assert.Equal(t, StatusFailed, d.Status)
	assert.Equal(t, r.Now().Add(30*24*time.Hour), d.FailedDeadline)

	q := create("badone.de")
	q.Fields["nserver"] = []string{"a.example.net", "b.example.net"}
	assert.Equal(t, StatusFailed, func() string { r.DomainCreate(q); return r.domains["badone.de"].Status }())
}
