//go:build unit

package rrisim

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	keyKSK = "257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"
	keyZSK = "256 3 13 GGGGHHHHIIIIJJJJKKKKLLLL"
)

func infoLines(resp Response, key string) []string {
	var out []string
	for _, f := range resp.Fields {
		if f.Key == key {
			out = append(out, f.Value)
		}
	}
	return out
}

func TestDnskeyCreateInfo(t *testing.T) {
	r := setupDom(t, Policy{}, "dnskey", "257  3 8   AAAABBBBCCCCDDDDEEEEFFFF")
	resp := r.DomainInfo(upd("example.de"))
	require.Equal(t, "success", resp.Result)
	assert.Equal(t, []string{keyKSK}, infoLines(resp, "Dnskey"))
	assert.NotContains(t, string(resp.Render("")), CodeDnskeySEP.ID)
	// foreign view shows nothing
	assert.Empty(t, infoLines(r.DomainInfo(mkReq("DENIC-9", "domain", "example.de")), "Dnskey"))
	// no keys: no lines
	r2 := setupDom(t, Policy{})
	assert.Empty(t, infoLines(r2.DomainInfo(upd("example.de")), "Dnskey"))
}

func TestDnskeyUpdateWholesale(t *testing.T) {
	r := setupDom(t, Policy{}, "dnskey", keyKSK)
	resp := r.DomainUpdate(upd("example.de", append(nsKV("ns3.example.net", "ns4.example.net"), "dnskey", keyZSK)...))
	require.Equal(t, "success", resp.Result)
	assert.Equal(t, CodeDnskeySEP.ID, resp.Messages[len(resp.Messages)-1].Code.ID)
	assert.Equal(t, []string{keyZSK}, r.domains["example.de"].Dnskeys)
	resp = r.DomainUpdate(upd("example.de", nsKV("ns3.example.net", "ns4.example.net")...))
	require.Equal(t, "success", resp.Result)
	assert.Empty(t, r.domains["example.de"].Dnskeys)
	// failed update leaves state unchanged
	require.Equal(t, "success", r.DomainUpdate(upd("example.de", append(nsKV("ns3.example.net", "ns4.example.net"), "dnskey", keyKSK)...)).Result)
	resp = r.DomainUpdate(upd("example.de", append(nsKV("ns5.example.net", "ns6.example.net"), "dnskey", "257 2 8 AAAABBBBCCCCDDDDEEEEFFFF")...))
	assert.Equal(t, CodeDnskeyInvalid.ID, firstCode(resp))
	assert.Equal(t, []string{keyKSK}, r.domains["example.de"].Dnskeys)
	assert.Equal(t, "ns3.example.net", r.domains["example.de"].Nservers[0].Host)
}

func TestDnskeyChProv(t *testing.T) {
	r := setupDom(t, Policy{}, "dnskey", keyKSK)
	withAI1(t, r, "pw")
	resp := r.DomainChProv(chprovReq(gainer, "example.de", "pw", "dnskey", keyZSK))
	require.Equal(t, "success", resp.Result, resp)
	assert.Equal(t, []string{keyZSK}, r.domains["example.de"].Dnskeys)
	assert.Equal(t, CodeDnskeySEP.ID, resp.Messages[len(resp.Messages)-1].Code.ID)
}

func TestDnskeyValidation(t *testing.T) {
	many := []string{}
	for i := 0; i < 21; i++ {
		many = append(many, fmt.Sprintf("257 3 8 AAAABBBBCCCCDDDDEEEE%04d", i))
	}
	cases := []struct {
		name string
		vals []string
		code Code
	}{
		{"protocol 2", []string{"257 2 8 AAAABBBBCCCCDDDDEEEEFFFF"}, CodeDnskeyInvalid},
		{"algorithm 1", []string{"257 3 1 AAAABBBBCCCCDDDDEEEEFFFF"}, CodeDnskeyInvalid},
		{"flags 0", []string{"0 3 8 AAAABBBBCCCCDDDDEEEEFFFF"}, CodeDnskeyInvalid},
		{"bad base64", []string{"257 3 8 !!!!BBBBCCCCDDDDEEEEFFFF"}, CodeDnskeyInvalid},
		{"21 entries", many, CodeDnskeyInvalid},
		{"duplicate", []string{keyKSK, keyKSK}, CodeDnskeyInvalid},
		{"three tokens", []string{"257 3 AAAABBBBCCCCDDDDEEEEFFFFGGGG"}, CodeDnskeyFormat},
		{"non numeric", []string{"x 3 8 AAAABBBBCCCCDDDDEEEEFFFF"}, CodeDnskeyFormat},
		{"too short", []string{"257 3 8 AAAA"}, CodeDnskeyFormat},
		{"too long", []string{"257 3 8 " + strings.Repeat("A", 1000)}, CodeDnskeyFormat},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newReg(t, Policy{})
			seedContacts(t, r)
			var kv []string
			for _, v := range tc.vals {
				kv = append(kv, "dnskey", v)
			}
			resp := r.DomainCreate(create("example.de", kv...))
			assert.Equal(t, "failed", resp.Result)
			assert.Equal(t, tc.code.ID, firstCode(resp))
			assert.Empty(t, r.domains)
		})
	}
}

func TestDnskeyFlags256Warning(t *testing.T) {
	r := newReg(t, Policy{})
	seedContacts(t, r)
	resp := r.DomainCreate(create("example.de", "dnskey", keyZSK))
	require.Equal(t, "success", resp.Result)
	last := resp.Messages[len(resp.Messages)-1]
	assert.Equal(t, CodeDnskeySEP.ID, last.Code.ID)
	assert.Contains(t, string(resp.Render("")), "WARNING: "+CodeDnskeySEP.ID)
	assert.False(t, dnskeyWarnings([]string{keyKSK}))
}
