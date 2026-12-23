//go:build unit

package rrisim

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func field(r Response, k string) (string, bool) {
	for _, f := range r.Fields {
		if f.Key == k {
			return f.Value, true
		}
	}
	return "", false
}

func setup(t *testing.T) *Registry {
	r := newReg(t, Policy{})
	seedContacts(t, r)
	q := create("example.de", "generalrequest", acc+"-R1")
	q.Fields["nserver"] = []string{"ns1.example.de 192.0.2.1", "ns2.example.net"}
	require.Equal(t, "success", r.DomainCreate(q).Result)
	return r
}

func TestDomainCheck(t *testing.T) {
	r := setup(t)
	free := r.DomainCheck(mkReq("DENIC-9", "domain", "free.de"))
	v, _ := field(free, "Status")
	assert.Equal(t, StatusFree, v)
	inv := r.DomainCheck(mkReq("DENIC-9", "domain", "foo.com"))
	v, _ = field(inv, "Status")
	assert.Equal(t, StatusInvalid, v)
	assert.Equal(t, CodeDomainMissing.ID, firstCode(r.DomainCheck(mkReq("DENIC-9"))))

	reg := r.DomainCheck(mkReq("DENIC-9", "domain", "example.de"))
	v, _ = field(reg, "Status")
	assert.Equal(t, StatusConnect, v)
	v, _ = field(reg, "RegAccId")
	assert.Equal(t, acc, v)
	_, has := field(reg, "AuthInfo")
	assert.False(t, has)

	exp := r.Now().Add(time.Hour)
	r.domains["example.de"].AuthInfo1 = &AuthInfo1{Expires: exp}
	r.domains["example.de"].AuthInfo2 = &AuthInfo2{Code: "s", Expires: exp}
	v, _ = field(r.DomainCheck(mkReq("DENIC-9", "domain", "example.de")), "AuthInfo")
	assert.Equal(t, "true", v)
	own := r.DomainCheck(mkReq(acc, "domain", "example.de"))
	v, _ = field(own, "AuthInfo1")
	assert.Equal(t, "2027-01-01T01:00:00Z", v)
	_, has = field(own, "AuthInfo2")
	assert.True(t, has)
}

func TestDomainInfoSponsor(t *testing.T) {
	r := setup(t)
	resp := r.DomainInfo(mkReq(acc, "domain", "example.de"))
	require.Equal(t, "success", resp.Result)
	var ns []string
	for _, f := range resp.Fields {
		if f.Key == "Nserver" {
			ns = append(ns, f.Value)
		}
	}
	assert.Equal(t, []string{"ns1.example.de 192.0.2.1", "ns2.example.net"}, ns)
	v, _ := field(resp, "RegistrationDate")
	assert.Equal(t, "2027-01-01T00:00:00Z", v)
	require.Len(t, resp.Blocks, 2)
	assert.Equal(t, "Holder", resp.Blocks[0].Header)
	assert.Equal(t, "General Request", resp.Blocks[1].Header)
	assert.Equal(t, "Handle", resp.Blocks[0].Fields[0].Key)

	rec := r.DomainInfo(mkReq(acc, "domain", "example.de", "recursive", "false"))
	assert.Empty(t, rec.Blocks[0].Fields)
	assert.Equal(t, CodeRecursiveBad.ID, firstCode(r.DomainInfo(mkReq(acc, "domain", "example.de", "recursive", "maybe"))))
	assert.Equal(t, CodeDomainNotExist.ID, firstCode(r.DomainInfo(mkReq(acc, "domain", "none.de"))))
}

func TestDomainInfoForeign(t *testing.T) {
	r := setup(t)
	resp := r.DomainInfo(mkReq("DENIC-9", "domain", "example.de"))
	keys := []string{}
	for _, f := range resp.Fields {
		keys = append(keys, f.Key)
	}
	assert.Equal(t, []string{"Domain", "Domain-Ace", "Status", "RegAccId", "RegAccName"}, keys)
	require.Len(t, resp.Blocks, 2)
	for _, b := range resp.Blocks {
		assert.Empty(t, b.Fields)
	}

	exp := r.Now().Add(time.Hour)
	sum := sha256.Sum256([]byte("hashme"))
	r.domains["example.de"].AuthInfo2 = &AuthInfo2{Code: "plain", Expires: exp}
	r.domains["example.de"].AuthInfo1 = &AuthInfo1{Hash: hex.EncodeToString(sum[:]), Expires: exp}
	for _, a := range []string{"plain", "hashme"} {
		resp = r.DomainInfo(mkReq("DENIC-9", "domain", "example.de", "authinfo", a))
		require.NotEmpty(t, resp.Blocks[0].Fields, a)
		for _, f := range resp.Blocks[0].Fields {
			assert.NotEqual(t, "Handle", f.Key)
		}
	}
	resp = r.DomainInfo(mkReq("DENIC-9", "domain", "example.de", "authinfo", "wrong"))
	assert.Empty(t, resp.Blocks[0].Fields)
	r.cfg.Clock.Advance(2 * time.Hour)
	resp = r.DomainInfo(mkReq("DENIC-9", "domain", "example.de", "authinfo", "plain"))
	assert.Empty(t, resp.Blocks[0].Fields, "expired")
}
