//go:build unit

package rrisim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func upd(domain string, kv ...string) Request {
	return mkReq(acc, append([]string{"domain", domain}, kv...)...)
}

func nsKV(a, b string) []string { return []string{"nserver", a, "nserver", b} }

func setupDom(t *testing.T, p Policy, extra ...string) *Registry {
	r := newReg(t, p)
	seedContacts(t, r)
	require.Equal(t, "success", r.DomainCreate(create("example.de", extra...)).Result)
	return r
}

func TestUpdateWholesale(t *testing.T) {
	r := setupDom(t, Policy{}, "generalrequest", acc+"-R1", "abusecontact", acc+"-R1")
	require.Equal(t, acc+"-R1", r.domains["example.de"].GeneralRequest)
	r.cfg.Clock.Advance(3600e9)
	resp := r.DomainUpdate(upd("example.de", nsKV("ns3.example.net", "ns4.example.net")...))
	require.Equal(t, "success", resp.Result)
	d := r.domains["example.de"]
	assert.Empty(t, d.GeneralRequest)
	assert.Empty(t, d.AbuseContact)
	assert.Equal(t, "ns3.example.net", d.Nservers[0].Host)
	assert.Equal(t, r.Now(), d.Changed)
	// holder unchanged is accepted, different set mismatches
	ok := r.DomainUpdate(upd("example.de", append(nsKV("ns1.example.net", "ns2.example.net"), "holder", acc+"-P1")...))
	assert.Equal(t, "success", ok.Result)
	r.ContactCreate(person(acc + "-P2"))
	bad := r.DomainUpdate(upd("example.de", append(nsKV("ns1.example.net", "ns2.example.net"), "holder", acc+"-P2")...))
	assert.Equal(t, CodeMockHolderMismatch.ID, firstCode(bad))
}

func TestUpdateErrors(t *testing.T) {
	r := setupDom(t, Policy{})
	ns := nsKV("ns1.example.net", "ns2.example.net")
	assert.Equal(t, CodeDomainNotExist.ID, firstCode(r.DomainUpdate(upd("free.de", ns...))))
	q := upd("example.de", ns...)
	q.RegAcc = "DENIC-9"
	resp := r.DomainUpdate(q)
	assert.Equal(t, CodeOtherProvider.ID, firstCode(resp))
	assert.Contains(t, resp.Messages[0].Text, "example.de")
	r.domains["example.de"].Status = StatusRedemption
	r.domains["example.de"].RedemptionEnd = r.Now().Add(DefaultRedemption)
	assert.Equal(t, CodeInRedemption.ID, firstCode(r.DomainUpdate(upd("example.de", ns...))))
	r.domains["example.de"].Status = StatusConnect
	assert.Equal(t, CodeNserverRange.ID, firstCode(r.DomainUpdate(upd("example.de", "nserver", "ns1.example.net"))))
	assert.Len(t, r.domains["example.de"].Nservers, 2)
}

func TestUpdateFailedTransitions(t *testing.T) {
	r := setupDom(t, Policy{FailingNameservers: []string{"bad.example.net"}})
	resp := r.DomainUpdate(upd("example.de", nsKV("bad.example.net", "ns2.example.net")...))
	assert.Equal(t, "success", resp.Result)
	assert.Equal(t, CodePredelegationFailed.ID, firstCode(resp))
	d := r.domains["example.de"]
	assert.Equal(t, StatusFailed, d.Status)
	first := d.FailedDeadline
	assert.Equal(t, r.Now().Add(r.cfg.FailedWindow), first)
	r.cfg.Clock.Advance(240 * 3600e9)
	r.DomainUpdate(upd("example.de", nsKV("bad.example.net", "ns2.example.net")...))
	assert.True(t, r.domains["example.de"].FailedDeadline.After(first))
	resp = r.DomainUpdate(upd("example.de", nsKV("ns1.example.net", "ns2.example.net")...))
	assert.Equal(t, CodeStatusConnect.ID, firstCode(resp))
	assert.Equal(t, StatusConnect, r.domains["example.de"].Status)
	assert.True(t, r.domains["example.de"].FailedDeadline.IsZero())
}

func TestChHolder(t *testing.T) {
	r := setupDom(t, Policy{})
	require.Equal(t, "success", r.ContactCreate(person(acc+"-P2")).Result)
	ns := nsKV("ns1.example.net", "ns2.example.net")
	assert.Equal(t, CodeMockNoHolder.ID, firstCode(r.DomainChHolder(upd("example.de", ns...))))
	r.domains["example.de"].AuthInfo2 = &AuthInfo2{Code: "x"}
	resp := r.DomainChHolder(upd("example.de", append(ns, "holder", acc+"-P2")...))
	require.Equal(t, "success", resp.Result)
	assert.Equal(t, CodeAuthInfoRemoved.ID, firstCode(resp))
	assert.Equal(t, CodeStatusConnect.ID, resp.Messages[1].Code.ID)
	d := r.domains["example.de"]
	assert.Equal(t, []string{acc + "-P2"}, d.Holders)
	assert.Nil(t, d.AuthInfo1)
	assert.Nil(t, d.AuthInfo2)
	assert.Equal(t, acc, d.Sponsor)
	// no AuthInfo: no INFO
	resp = r.DomainChHolder(upd("example.de", append(ns, "holder", acc+"-P1")...))
	assert.Equal(t, CodeStatusConnect.ID, firstCode(resp))
}
