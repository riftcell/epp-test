//go:build unit

package rrisim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const gainer = "DENIC-9"

func chprovReq(regacc, domain, authinfo string, extra ...string) Request {
	kv := []string{"domain", domain, "holder", gainer + "-P1", "nserver", "ns3.example.net", "nserver", "ns4.example.net"}
	if authinfo != "" {
		kv = append(kv, "authinfo", authinfo)
	}
	return mkReq(regacc, append(kv, extra...)...)
}

func withAI1(t *testing.T, r *Registry, plain string) {
	t.Helper()
	require.Equal(t, "success", r.CreateAuthInfo1(ai1("example.de", hashOf(plain), "20270105")).Result)
}

func TestChProvAuthInfo1(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq(gainer, "domain", "example.de")).Result)
	resp := r.DomainChProv(chprovReq(gainer, "example.de", "pw"))
	require.Equal(t, "success", resp.Result, resp)
	d := r.domains["example.de"]
	assert.Equal(t, gainer, d.Sponsor)
	assert.Equal(t, []string{gainer + "-P1"}, d.Holders)
	assert.Equal(t, "ns3.example.net", d.Nservers[0].Host)
	assert.Equal(t, r.Now(), d.Changed)
	assert.Nil(t, d.AuthInfo1)
	// holder changed: AuthInfo2 is cleared too, reply carries the INFO
	assert.Nil(t, d.AuthInfo2)
	assert.Equal(t, CodeAuthInfoRemoved.ID, firstCode(resp))
	assert.Equal(t, CodeStatusConnect.ID, resp.Messages[len(resp.Messages)-1].Code.ID)
}

func TestChProvAuthInfo1KeepsAuthInfo2WhenHolderSame(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq(gainer, "domain", "example.de")).Result)
	// shared handle: the gainer reuses the holder of the stored domain
	r.contacts[acc+"-P1"].Owner = gainer
	q := chprovReq(gainer, "example.de", "pw")
	q.Fields["holder"] = []string{acc + "-P1"}
	require.Equal(t, "success", r.DomainChProv(q).Result)
	d := r.domains["example.de"]
	assert.Nil(t, d.AuthInfo1)
	assert.NotNil(t, d.AuthInfo2)
}

func TestChProvAuthInfo2(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq(gainer, "domain", "example.de")).Result)
	code, _, _ := r.AuthInfo2Of("example.de")
	resp := r.DomainChProv(chprovReq(gainer, "example.de", code))
	require.Equal(t, "success", resp.Result, resp)
	d := r.domains["example.de"]
	assert.Nil(t, d.AuthInfo1)
	assert.Nil(t, d.AuthInfo2)
	assert.Equal(t, gainer, d.Sponsor)
	assert.Empty(t, resp.Fields, "no AuthInfo in the reply")
}

func TestChProvErrors(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	code := func(q Request) string { return firstCode(r.DomainChProv(q)) }
	assert.Equal(t, CodeAuthInfoMismatch.ID, code(chprovReq(gainer, "example.de", "wrong")))
	assert.Equal(t, CodeAuthInfoMissing.ID, code(chprovReq(gainer, "example.de", "")))
	assert.Equal(t, CodeOwnDomain.ID, code(chprovReq(acc, "example.de", "pw")))
	assert.Equal(t, CodeDomainNotExist.ID, code(chprovReq(gainer, "free.de", "pw")))
	noHolder := chprovReq(gainer, "example.de", "pw")
	delete(noHolder.Fields, "holder")
	assert.Equal(t, CodeChprovDataMissing.ID, code(noHolder))
	foreign := chprovReq(gainer, "example.de", "pw")
	foreign.Fields["holder"] = []string{acc + "-P1"}
	assert.Equal(t, CodeContactOtherProvider.ID, code(foreign))
	missing := chprovReq(gainer, "example.de", "pw")
	missing.Fields["holder"] = []string{gainer + "-GONE"}
	assert.Equal(t, CodeContactNotExist.ID, code(missing))
	one := chprovReq(gainer, "example.de", "pw")
	one.Fields["nserver"] = []string{"ns3.example.net"}
	assert.Equal(t, CodeNserverRange.ID, code(one))
	dup := chprovReq(gainer, "example.de", "pw")
	dup.Fields["nserver"] = []string{"ns3.example.net", "ns3.example.net"}
	assert.Equal(t, CodeNserverDup.ID, code(dup))
	// expired AuthInfo1
	r.cfg.Clock.Advance(40 * 24 * 3600e9)
	assert.Equal(t, CodeAuthInfoMismatch.ID, code(chprovReq(gainer, "example.de", "pw")))
}

func TestChProvRedemptionOnlyAuthInfo2(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.DomainDelete(mkReq(acc, "domain", "example.de")).Result)
	assert.Equal(t, CodeAuthInfoMismatch.ID, firstCode(r.DomainChProv(chprovReq(gainer, "example.de", "pw"))))
	// even a stored AuthInfo1 is not usable in redemption
	r.domains["example.de"].AuthInfo1 = &AuthInfo1{Hash: hashOf("pw"), Expires: r.Now().Add(48 * 3600e9)}
	assert.Equal(t, CodeAuthInfoMismatch.ID, firstCode(r.DomainChProv(chprovReq(gainer, "example.de", "pw"))))
	r.domains["example.de"].AuthInfo1 = nil
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq(gainer, "domain", "example.de")).Result)
	code, _, _ := r.AuthInfo2Of("example.de")
	created := r.domains["example.de"].Created
	require.Equal(t, "success", r.DomainChProv(chprovReq(gainer, "example.de", code)).Result)
	d := r.domains["example.de"]
	assert.Equal(t, StatusConnect, d.Status)
	assert.True(t, d.RedemptionEnd.IsZero())
	assert.Empty(t, d.DeletedBy)
	assert.Equal(t, created, d.Created)
}

func TestChProvPredelegationFailed(t *testing.T) {
	r := setupDom(t, Policy{FailingNameservers: []string{"ns3.example.net"}})
	withAI1(t, r, "pw")
	resp := r.DomainChProv(chprovReq(gainer, "example.de", "pw"))
	require.Equal(t, "success", resp.Result)
	assert.Equal(t, CodePredelegationFailed.ID, resp.Messages[len(resp.Messages)-1].Code.ID)
	d := r.domains["example.de"]
	assert.Equal(t, StatusFailed, d.Status)
	assert.False(t, d.FailedDeadline.IsZero())
}

func TestChProvNoPartialStateOnFailure(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	before, err := r.State()
	require.NoError(t, err)
	bad := chprovReq(gainer, "example.de", "pw")
	bad.Fields["nserver"] = []string{"ns3.example.net"}
	require.Equal(t, "failed", r.DomainChProv(bad).Result)
	after, err := r.State()
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestChProvQueueNotice(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.DomainChProv(chprovReq(gainer, "example.de", "pw")).Result)
	require.Len(t, r.queues[acc], 1)
	m := r.queues[acc][0]
	assert.Equal(t, "chprovauthinfo", m.Type)
	assert.Equal(t, "example.de", m.Domain)
	assert.Equal(t, r.Now(), m.Time)
	assert.Contains(t, m.Fields, KV{"Chprov-to", gainer})
	assert.Contains(t, m.Fields, KV{"Chprov-from", acc})
	assert.Empty(t, r.queues[gainer])
}

func TestChProvTransitAuthInfo1Fails(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	d := r.domains["example.de"]
	d.Sponsor, d.Transit = DenicSponsor, true
	assert.Equal(t, CodeAuthInfoMismatch.ID, firstCode(r.DomainChProv(chprovReq(gainer, "example.de", "pw"))))
}
