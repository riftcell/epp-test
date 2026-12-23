//go:build unit

package rrisim

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

func hashOf(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func ai1(domain, hash, exp string) Request {
	return mkReq(acc, "domain", domain, "authinfohash", hash, "authinfoexpire", exp)
}

func TestAuthInfo1Create(t *testing.T) {
	r := setupDom(t, Policy{})
	h := strings.ToUpper(hashOf("pw"))
	resp := r.CreateAuthInfo1(ai1("example.de", h, "20270104"))
	require.Equal(t, "success", resp.Result, resp)
	assert.Equal(t, CodeStatusConnect.ID, firstCode(resp))
	v, _ := field(resp, "AuthInfoExpire")
	assert.Equal(t, "2027-01-04T00:00:00Z", v)
	d := r.domains["example.de"]
	assert.Equal(t, hashOf("pw"), d.AuthInfo1.Hash)
	assert.Equal(t, CodeAuthInfo1Exists.ID, firstCode(r.CreateAuthInfo1(ai1("example.de", h, "20270104"))))
	// foreign INFO with the plain AuthInfo shows data
	k, ok := matchAuthInfo(d, "pw", r.Now())
	assert.True(t, ok)
	assert.Equal(t, 1, k)
	_, ok = matchAuthInfo(d, "bad", r.Now())
	assert.False(t, ok)
}

func TestAuthInfo1Errors(t *testing.T) {
	r := setupDom(t, Policy{})
	h := hashOf("pw")
	code := func(q Request) string { return firstCode(r.CreateAuthInfo1(q)) }
	assert.Equal(t, CodeAuthInfoHashOnce.ID, code(mkReq(acc, "domain", "example.de", "authinfoexpire", "20270104")))
	assert.Equal(t, CodeAuthInfoExpireOnce.ID, code(mkReq(acc, "domain", "example.de", "authinfohash", h)))
	assert.Equal(t, CodeAuthInfoHashOnce.ID, code(mkReq(acc, "domain", "example.de", "authinfohash", h, "authinfohash", h, "authinfoexpire", "20270104")))
	assert.Equal(t, CodeAuthInfoHashBad.ID, code(ai1("example.de", "abc", "20270104")))
	assert.Equal(t, CodeAuthInfoExpireBad.ID, code(ai1("example.de", h, "2027-01-04")))
	assert.Equal(t, CodeDomainNotExist.ID, code(ai1("free.de", h, "20270104")))
	other := ai1("example.de", h, "20270104")
	other.RegAcc = "DENIC-9"
	assert.Equal(t, CodeOtherProvider.ID, code(other))
	assert.Equal(t, CodeMockAuthInfoExpireRange.ID, code(ai1("example.de", h, "20270101")))
	assert.Equal(t, CodeMockAuthInfoExpireRange.ID, code(ai1("example.de", h, "20270201")))
	assert.Nil(t, r.domains["example.de"].AuthInfo1)
	assert.Equal(t, "success", r.CreateAuthInfo1(ai1("example.de", h, "20270131")).Result)
	r2 := setupDom(t, Policy{})
	r2.domains["example.de"].Status = StatusRedemption
	r2.domains["example.de"].RedemptionEnd = r2.Now().Add(DefaultRedemption)
	assert.Equal(t, CodeInRedemption.ID, firstCode(r2.CreateAuthInfo1(ai1("example.de", h, "20270104"))))
	r2.domains["example.de"].Status = StatusConnect
	r2.domains["example.de"].Transit = true
	assert.Equal(t, CodeOtherProvider.ID, firstCode(r2.CreateAuthInfo1(ai1("example.de", h, "20270104"))))
}

func TestAuthInfo2Create(t *testing.T) {
	r := setupDom(t, Policy{})
	resp := r.CreateAuthInfo2(mkReq(acc, "domain", "example.de"))
	require.Equal(t, "success", resp.Result)
	v, _ := field(resp, "AuthInfoExpire")
	assert.Equal(t, "2027-01-31T00:00:00Z", v)
	code, _, ok := r.AuthInfo2Of("example.de")
	require.True(t, ok)
	assert.Len(t, code, 16)
	assert.NotContains(t, string(resp.Render("s")), code)
	assert.Equal(t, CodeAuthInfo2Exists.ID, firstCode(r.CreateAuthInfo2(mkReq(acc, "domain", "example.de"))))
	assert.Equal(t, CodeDomainNotExist.ID, firstCode(r.CreateAuthInfo2(mkReq(acc, "domain", "free.de"))))
	m := r.queues[acc]
	require.Len(t, m, 1)
	assert.Equal(t, "authinfo2notify", m[0].Type)
	assert.Equal(t, "example.de", m[0].Domain)
	_, ok = matchAuthInfo(r.domains["example.de"], code, r.Now())
	assert.True(t, ok)
}

func TestAuthInfo2AnyRegAcc(t *testing.T) {
	r := setupDom(t, Policy{})
	resp := r.CreateAuthInfo2(mkReq("DENIC-9", "domain", "example.de"))
	require.Equal(t, "success", resp.Result)
	assert.Len(t, r.queues[acc], 1)
	assert.Empty(t, r.queues["DENIC-9"])
	// Transit-held domain: still allowed (takeover path)
	r2 := setupDom(t, Policy{})
	r2.domains["example.de"].Transit = true
	assert.Equal(t, "success", r2.CreateAuthInfo2(mkReq("DENIC-9", "domain", "example.de")).Result)
	// redemption allowed
	r3 := setupDom(t, Policy{})
	r3.domains["example.de"].Status = StatusRedemption
	r3.domains["example.de"].RedemptionEnd = r3.Now().Add(DefaultRedemption)
	assert.Equal(t, "success", r3.CreateAuthInfo2(mkReq("DENIC-9", "domain", "example.de")).Result)
}

func TestAuthInfo2FixedUnderDenicTest(t *testing.T) {
	r := New(Config{Clock: simtime.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), Preset: "denic-test", AuthInfo2Fixed: "secret"})
	seedContacts(t, r)
	require.Equal(t, "success", r.DomainCreate(create("example.de")).Result)
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq("DENIC-9", "domain", "example.de")).Result)
	code, _, _ := r.AuthInfo2Of("example.de")
	assert.Equal(t, "secret", code)
}

func TestChHolderClearsStoredAuthInfo(t *testing.T) {
	r := setupDom(t, Policy{})
	require.Equal(t, "success", r.CreateAuthInfo1(ai1("example.de", hashOf("pw"), "20270104")).Result)
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq("DENIC-9", "domain", "example.de")).Result)
	resp := r.DomainChHolder(upd("example.de", append(nsKV("ns1.example.net", "ns2.example.net"), "holder", acc+"-P1")...))
	require.Equal(t, "success", resp.Result, resp)
	found := false
	for _, m := range resp.Messages {
		if m.Code.ID == "16330088732" {
			found = true
		}
	}
	assert.True(t, found)
	d := r.domains["example.de"]
	assert.Nil(t, d.AuthInfo1)
	assert.Nil(t, d.AuthInfo2)
	resp = r.DomainChHolder(upd("example.de", append(nsKV("ns1.example.net", "ns2.example.net"), "holder", acc+"-P1")...))
	for _, m := range resp.Messages {
		assert.NotEqual(t, "16330088732", m.Code.ID)
	}
}

func TestAuthInfoExpireQueue(t *testing.T) {
	r := setupDom(t, Policy{})
	require.Equal(t, "success", r.CreateAuthInfo1(ai1("example.de", hashOf("pw"), "20270103")).Result)
	require.Equal(t, "success", r.CreateAuthInfo2(mkReq("DENIC-9", "domain", "example.de")).Result)
	_, err := r.AdvanceBy("72h")
	require.NoError(t, err)
	assert.Nil(t, r.domains["example.de"].AuthInfo1)
	assert.NotNil(t, r.domains["example.de"].AuthInfo2)
	var exp []QueueMsg
	for _, m := range r.queues[acc] {
		if m.Type == "authinfoexpire" {
			exp = append(exp, m)
		}
	}
	require.Len(t, exp, 1)
	assert.Equal(t, time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC), exp[0].Time)
	assert.Equal(t, "2027-01-03T00:00:00Z", exp[0].Fields[0].Value)
}
