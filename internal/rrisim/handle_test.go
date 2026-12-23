//go:build unit

package rrisim

import (
	"testing"

	"github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
)

func TestParseHandle(t *testing.T) {
	ra, code, ok := ParseHandle("DENIC-1000042-P1")
	assert.True(t, ok)
	assert.Equal(t, "DENIC-1000042", ra)
	assert.Equal(t, "P1", code)
	for _, s := range []string{"bad", "", "DENIC-1-", "DENIC-x-P1", "DENIC-1000042-P 1"} {
		_, _, ok := ParseHandle(s)
		assert.False(t, ok, s)
	}
	_, _, ok = ParseHandle("DENIC-1000042-" + "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	assert.False(t, ok, "too long")
}

func TestParseHandleOracle(t *testing.T) {
	valid := []string{"DENIC-1000042-P1", "DENIC-1-A", "DENIC-1000006-SOME-CODE", "DENIC-42-x.y_z", "DENIC-7-ab12"}
	invalid := []string{"bad", "DENIC-x-P1", "FOO-1-P1", "DENIC-1", "DENIC--P1"}
	for _, s := range valid {
		_, err := rri.ParseDenicHandle(s)
		_, _, ok := ParseHandle(s)
		assert.NoError(t, err, s)
		assert.True(t, ok, s)
	}
	for _, s := range invalid {
		_, err := rri.ParseDenicHandle(s)
		_, _, ok := ParseHandle(s)
		assert.Error(t, err, s)
		assert.False(t, ok, s)
	}
}

func TestIsDenicRegAcc(t *testing.T) {
	assert.True(t, IsDenicRegAcc("DENIC-1000042"))
	assert.False(t, IsDenicRegAcc("alice"))
	assert.False(t, IsDenicRegAcc("DENIC-1000042-P1"))
}

func TestPolicyMatching(t *testing.T) {
	p := Policy{FailingNameservers: []string{"Bad.NS.example."}, FailingDomains: []string{"Fail.de"}}
	assert.True(t, p.failsNS("bad.ns.example"))
	assert.True(t, p.failsNS("BAD.ns.example."))
	assert.False(t, p.failsNS("good.example"))
	assert.True(t, p.failsDomain("fail.DE."))
	assert.False(t, p.failsDomain("ok.de"))
	assert.Equal(t, "a.de", normName(" A.DE. "))
}

func TestDomainClone(t *testing.T) {
	d := Domain{Holders: []string{"a"}, Nservers: []Nserver{{Host: "h", Addrs: []string{"1"}}}, AuthInfo2: &AuthInfo2{Code: "x"}}
	c := d.clone()
	c.Holders[0] = "z"
	c.Nservers[0].Addrs[0] = "9"
	c.AuthInfo2.Code = "y"
	assert.Equal(t, "a", d.Holders[0])
	assert.Equal(t, "1", d.Nservers[0].Addrs[0])
	assert.Equal(t, "x", d.AuthInfo2.Code)
}
