//go:build unit

package rrisim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransitEffects(t *testing.T) {
	r := setupDom(t, Policy{}, "generalrequest", acc+"-R1", "abusecontact", acc+"-R1")
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq(gainer, "domain", "example.de")).Result)
	r.cfg.Clock.Advance(3600e9)
	resp := r.DomainTransit(mkReq(acc, "domain", "example.de"))
	require.Equal(t, "success", resp.Result, resp)
	assert.Equal(t, CodeAuthInfoRemoved.ID, firstCode(resp))
	d := r.domains["example.de"]
	assert.Equal(t, DenicSponsor, d.Sponsor)
	assert.True(t, d.Transit)
	assert.Nil(t, d.AuthInfo1)
	assert.NotNil(t, d.AuthInfo2)
	assert.Empty(t, d.GeneralRequest)
	assert.Empty(t, d.AbuseContact)
	assert.Equal(t, []string{acc + "-P1"}, d.Holders)
	assert.Equal(t, StatusConnect, d.Status)
	assert.Equal(t, "ns1.example.net", d.Nservers[0].Host)
	assert.Equal(t, r.Now(), d.Changed)
	require.Len(t, r.queues[acc], 1, "only the authinfo2notify, none for TRANSIT")
	assert.Equal(t, "authinfo2notify", r.queues[acc][0].Type)
	// former sponsor is now foreign
	assert.Equal(t, CodeOtherProvider.ID, firstCode(r.DomainUpdate(upd("example.de", nsKV("a.example.net", "b.example.net")...))))
	assert.Equal(t, CodeOtherProvider.ID, firstCode(r.DomainDelete(mkReq(acc, "domain", "example.de"))))
	assert.Equal(t, CodeOtherProvider.ID, firstCode(r.DomainChHolder(upd("example.de", append(nsKV("a.example.net", "b.example.net"), "holder", acc+"-P1")...))))
}

func TestTransitDisconnect(t *testing.T) {
	r := setupDom(t, Policy{})
	require.Equal(t, "success", r.DomainTransit(mkReq(acc, "domain", "example.de", "disconnect", "TRUE")).Result)
	d := r.domains["example.de"]
	require.Len(t, d.Nservers, 1)
	assert.Equal(t, transitDisconnectNS, d.Nservers[0].Host)
}

func TestTransitErrors(t *testing.T) {
	r := setupDom(t, Policy{})
	code := func(q Request) string { return firstCode(r.DomainTransit(q)) }
	assert.Equal(t, CodeOtherProvider.ID, code(mkReq(gainer, "domain", "example.de")))
	assert.Equal(t, CodeDomainNotExist.ID, code(mkReq(acc, "domain", "free.de")))
	assert.Equal(t, CodeRecursiveBad.ID, code(mkReq(acc, "domain", "example.de", "disconnect", "maybe")))
	r.domains["example.de"].Status = StatusFailed
	assert.Equal(t, CodeMockTransitFailed.ID, code(mkReq(acc, "domain", "example.de")))
	r.domains["example.de"].Status = StatusRedemption
	r.domains["example.de"].RedemptionEnd = r.Now().Add(DefaultRedemption)
	assert.Equal(t, CodeInRedemption.ID, code(mkReq(acc, "domain", "example.de")))
	r.domains["example.de"].Status = StatusConnect
	require.Equal(t, "success", r.DomainTransit(mkReq(acc, "domain", "example.de")).Result)
	r.domains["example.de"].Sponsor = acc // force sponsor match to hit the already-transit branch
	assert.Equal(t, CodeMockTransitAlready.ID, code(mkReq(acc, "domain", "example.de")))
}

func TestTransitTakeoverViaAuthInfo2(t *testing.T) {
	r := setupDom(t, Policy{})
	withAI1(t, r, "pw")
	require.Equal(t, "success", r.DomainTransit(mkReq(acc, "domain", "example.de", "disconnect", "true")).Result)
	assert.Equal(t, CodeAuthInfoMismatch.ID, firstCode(r.DomainChProv(chprovReq(gainer, "example.de", "pw"))))
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq(gainer, "domain", "example.de")).Result)
	// DENIC sponsor gets no notice; the AuthInfo2 notify went to nobody
	assert.Empty(t, r.queues[DenicSponsor])
	code, _, _ := r.AuthInfo2Of("example.de")
	require.Equal(t, "success", r.DomainChProv(chprovReq(gainer, "example.de", code)).Result)
	d := r.domains["example.de"]
	assert.False(t, d.Transit)
	assert.Equal(t, gainer, d.Sponsor)
	assert.Empty(t, r.queues[DenicSponsor])
}

func TestTransitStateRoundTrip(t *testing.T) {
	r := setupDom(t, Policy{})
	require.Equal(t, "success", r.DomainTransit(mkReq(acc, "domain", "example.de")).Result)
	st, err := r.State()
	require.NoError(t, err)
	require.Len(t, st.Domains, 1)
	assert.True(t, st.Domains[0].Transit)
}

func TestLoginReservedSponsorRefused(t *testing.T) {
	for _, users := range []map[string]string{nil, {"DENIC": "d41d8cd98f00b204e9800998ecf8427e"}} {
		r := newRegCfg(t, users)
		for _, u := range []string{"DENIC", "denic", " Denic "} {
			s := &Session{}
			resp := r.Login(s, kv("user", u, "password", ""))
			assert.Equal(t, "failed", resp.Result)
			assert.Equal(t, CodeLoginFirst.ID, firstCode(resp))
			assert.False(t, s.LoggedIn)
		}
	}
}
