//go:build unit

package rrisim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mmSetup(t *testing.T) (*Registry, *Session) {
	r := newReg(t, Policy{})
	seedContacts(t, r)
	q := create("example.de", "generalrequest", acc+"-R1")
	require.Equal(t, "success", r.DomainCreate(q).Result)
	return r, login(t, r)
}

func TestMismatchDomain(t *testing.T) {
	r, s := mmSetup(t)
	for _, a := range []string{"CHECK", "INFO"} {
		resp := r.Handle(s, kv("action", a, "domain", "example.de"), HandleOptions{Mismatch: true})
		require.Equal(t, "success", resp.Result)
		v, _ := field(resp, "Domain")
		assert.Equal(t, "mismatch-example.de", v, a)
		v, _ = field(resp, "Domain-Ace")
		assert.Equal(t, "mismatch-example.de", v, a)
	}
	// state untouched
	resp := r.Handle(s, kv("action", "INFO", "domain", "example.de"), HandleOptions{})
	v, _ := field(resp, "Domain")
	assert.Equal(t, "example.de", v)
}

func TestMismatchContact(t *testing.T) {
	r, s := mmSetup(t)
	for _, a := range []string{"CHECK", "INFO"} {
		resp := r.Handle(s, kv("action", a, "object", "contact", "handle", acc+"-P1"), HandleOptions{Mismatch: true})
		require.Equal(t, "success", resp.Result, a)
		v, _ := field(resp, "Handle")
		assert.Equal(t, "mismatch-"+acc+"-P1", v, a)
	}
}

func TestMismatchExempt(t *testing.T) {
	r, s := mmSetup(t)
	f := kv("action", "INFO", "domain", "nope.de")
	assert.Equal(t, r.Handle(s, f, HandleOptions{}), r.Handle(s, f, HandleOptions{Mismatch: true}))
	d := Response{Result: "success", Fields: []KV{{"Domain", "x.de"}}}
	assert.Equal(t, d, ApplyMismatch("DELETE", d))
	assert.Equal(t, d, ApplyMismatch("create", d))
	nf := Response{Result: "success", Fields: []KV{{"Status", "free"}}}
	assert.Equal(t, nf, ApplyMismatch("CHECK", nf))
	in := Response{Result: "success", Fields: []KV{{"Domain", "x.de"}}}
	_ = ApplyMismatch("CHECK", in)
	assert.Equal(t, "x.de", in.Fields[0].Value)
}

func TestMismatchOffIdentical(t *testing.T) {
	r, s := mmSetup(t)
	f := kv("action", "INFO", "domain", "example.de")
	assert.Equal(t, r.Handle(s, f, HandleOptions{}).Render("1"), r.Handle(s, f, HandleOptions{Mismatch: false}).Render("1"))
}
