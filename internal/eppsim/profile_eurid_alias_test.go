//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

const (
	euridAliasContact = "http://www.eurid.eu/xml/epp/contact-ext-1.4"
	euridAliasDomain  = "http://www.eurid.eu/xml/epp/domain-ext-2.6"
	euridAliasAuth    = "http://www.eurid.eu/xml/epp/authInfo-1.1"
)

var euridAliasURIs = []string{euridAliasContact, euridAliasDomain, euridAliasAuth}

func euridAliasExt(typ string) string {
	return `<contact-ext:create xmlns:contact-ext="` + euridAliasContact + `"><contact-ext:type>` + typ + `</contact-ext:type></contact-ext:create>`
}

func TestEuridAliasLoginStrict(t *testing.T) {
	cfg := euridCfg(t)
	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	assert.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, euridAliasURIs, "L-1")), `code="1000"`)
}

func TestEuridAliasUnknownRejectedStrict(t *testing.T) {
	cfg := euridCfg(t)
	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	got := roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, []string{"http://www.eurid.eu/xml/epp/other-1.0"}, "L-1"))
	assert.NotContains(t, got, `code="1000"`)
}

func TestEuridAliasContactCreate(t *testing.T) {
	cfg := euridCfg(t)
	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, euridAliasURIs, "L-1")), `code="1000"`)
	got := roundTrip(t, c, euridCreate("a-1", euridAliasExt("tech"), "C-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, `code="2103"`)
	got = roundTrip(t, c, euridCreate("a-2", euridAliasExt("admin"), "C-2"))
	assert.Contains(t, got, `code="2306"`)
}

func TestEuridAliasNotAcceptedElsewhere(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	got := roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, euridAliasURIs, "L-1"))
	assert.NotContains(t, got, `code="1000"`)
}

func TestEuridAliasGreetingUnchanged(t *testing.T) {
	g := dialServerRaw(t, startServer(t, New(Config{RegistryProfile: "eurid"})))
	assert.NotContains(t, g, "www.eurid.eu")
	assert.NotContains(t, g, "authInfo-1.1")
}

func TestSessionDeclaredForm(t *testing.T) {
	const canon = "urn:ietf:params:xml:ns:contact-ext-1.3"
	s := newSession()
	s.canon = func(u string) string {
		if u == euridAliasContact {
			return canon
		}
		return u
	}
	s.login(loginStub{ext: []string{euridAliasContact}}.l())
	assert.Equal(t, euridAliasContact, s.declaredForm(canon))
	assert.True(t, s.hasExtURI(canon))
	assert.Equal(t, "", s.declaredForm("urn:x:none"))
	s2 := newSession()
	s2.login(loginStub{ext: []string{canon}}.l())
	assert.Equal(t, canon, s2.declaredForm(canon))
}

type loginStub struct{ ext []string }

func (l loginStub) l() *command.Login { return &command.Login{ClID: "r", ExtURIs: l.ext} }
