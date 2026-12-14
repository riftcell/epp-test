//go:build unit

package profile

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func inxProfile(t *testing.T) (*Profile, Env) {
	t.Helper()
	p, err := Get("internetx")
	require.NoError(t, err)
	return p, Env{ClID: "reg-a"}
}

func feeFrame(check string) []byte {
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check/><extension>` + check + `</extension></command></epp>`)
}

func feeReq(inner string) string {
	return `<fee:check xmlns:fee="urn:ietf:params:xml:ns:epp:fee-1.0">` + inner + `</fee:check>`
}

func names(ns ...string) []store.CheckResult {
	var out []store.CheckResult
	for _, n := range ns {
		out = append(out, store.CheckResult{Name: n, Avail: true})
	}
	return out
}

func TestInternetxFeeNoExtension(t *testing.T) {
	p, env := inxProfile(t)
	s, rej := p.DomainCheckExt(env, feeFrame(``), names("example.com"))
	assert.Empty(t, s)
	assert.Nil(t, rej)
}

func TestInternetxFeeChkData(t *testing.T) {
	p, env := inxProfile(t)
	req := feeReq(`<fee:command name="create"/>`)
	validateXSD(t, feeXSD, []byte(req))
	s, rej := p.DomainCheckExt(env, feeFrame(req), names("example.com", "premium-shop.com"))
	require.Nil(t, rej)
	validateXSD(t, feeXSD, []byte(s))
	assert.Contains(t, s, `<fee:currency>EUR</fee:currency>`)
	assert.Contains(t, s, `<fee:cd avail="1"><fee:objID>example.com</fee:objID><fee:command name="create" standard="1"><fee:period unit="y">1</fee:period><fee:fee>10.00</fee:fee></fee:command></fee:cd>`)
	assert.Contains(t, s, `<fee:objID>premium-shop.com</fee:objID><fee:class>premium</fee:class><fee:command name="create" standard="0"><fee:period unit="y">1</fee:period><fee:fee>500.00</fee:fee>`)
}

func TestInternetxFeePeriodsAndCommands(t *testing.T) {
	p, env := inxProfile(t)
	req := feeReq(`<fee:currency>EUR</fee:currency><fee:command name="renew"><fee:period unit="y">3</fee:period></fee:command>` +
		`<fee:command name="restore"/><fee:command name="update"/><fee:command name="delete"/><fee:command name="custom"/>` +
		`<fee:command name="transfer"><fee:period unit="m">13</fee:period></fee:command>`)
	validateXSD(t, feeXSD, []byte(req))
	s, rej := p.DomainCheckExt(env, feeFrame(req), names("example.com"))
	require.Nil(t, rej)
	validateXSD(t, feeXSD, []byte(s))
	assert.Contains(t, s, `<fee:command name="renew" standard="1"><fee:period unit="y">3</fee:period><fee:fee>30.00</fee:fee>`)
	assert.Contains(t, s, `<fee:command name="restore" standard="1"><fee:fee>50.00</fee:fee></fee:command>`)
	for _, c := range []string{"update", "delete", "custom"} {
		assert.Contains(t, s, `<fee:command name="`+c+`" standard="1"><fee:fee>0.00</fee:fee></fee:command>`)
	}
	assert.Contains(t, s, `<fee:command name="transfer" standard="1"><fee:period unit="m">13</fee:period><fee:fee>20.00</fee:fee>`)
}

func TestInternetxFeeUnknownTLD(t *testing.T) {
	p, env := inxProfile(t)
	s, rej := p.DomainCheckExt(env, feeFrame(feeReq(`<fee:command name="create"/>`)), names("example.zz"))
	require.Nil(t, rej)
	validateXSD(t, feeXSD, []byte(s))
	assert.Contains(t, s, `<fee:cd avail="0"><fee:objID>example.zz</fee:objID><fee:reason>no fee data for TLD zz</fee:reason></fee:cd>`)
	assert.NotContains(t, s, `<fee:command`)
}

func TestInternetxFeeRejections(t *testing.T) {
	p, env := inxProfile(t)
	tests := []struct {
		name  string
		inner string
		code  result.Code
		id    string
		text  string
	}{
		{"currency", `<fee:currency>USD</fee:currency><fee:command name="create"/>`, result.CodePolicyError, RuleInternetxFeeCurrency, "only EUR is offered"},
		{"no command", ``, result.CodeParamMissing, RuleInternetxFeeCommands, "fee:check needs at least one command"},
		{"bad command", `<fee:command name="bogus"/>`, result.CodeParamSyntax, RuleInternetxFeeCommands, "command must be"},
		{"unit d", `<fee:command name="renew"><fee:period unit="d">1</fee:period></fee:command>`, result.CodeParamSyntax, RuleInternetxFeeCommands, "period must be 1-99 y or m"},
		{"zero", `<fee:command name="renew"><fee:period unit="y">0</fee:period></fee:command>`, result.CodeParamSyntax, RuleInternetxFeeCommands, "period must be 1-99 y or m"},
		{"hundred", `<fee:command name="renew"><fee:period unit="y">100</fee:period></fee:command>`, result.CodeParamSyntax, RuleInternetxFeeCommands, "period must be 1-99 y or m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, rej := p.DomainCheckExt(env, feeFrame(feeReq(tt.inner)), names("example.com"))
			require.NotNil(t, rej)
			assert.Equal(t, tt.code, rej.Code)
			assert.Contains(t, rej.Reason, "["+tt.id+"] "+tt.text)
		})
	}
}

func TestInternetxFeeEmitOff(t *testing.T) {
	p, env := inxProfile(t)
	env.Emit = func(string) bool { return false }
	s, rej := p.DomainCheckExt(env, feeFrame(feeReq(`<fee:command name="create"/>`)), names("example.com"))
	assert.Empty(t, s)
	assert.Nil(t, rej)
}

func drFrame(strict string) []byte {
	ext := `<domainrobot:contact xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0">` + strict + `</domainrobot:contact>`
	return feeFrame(ext)
}

func ptr(s string) *string { return &s }

func goodCreate() store.ContactCreate {
	return store.ContactCreate{
		Voice:  &store.Phone{Number: "+49.301234567"},
		Email:  ptr("a@example.com"),
		Postal: []store.PostalInfoInput{{Type: "int", Addr: &store.AddrInput{CC: ptr("DE")}}},
	}
}

func TestInternetxStrict(t *testing.T) {
	p, env := inxProfile(t)
	for _, v := range []string{"true", "false", "1", "0", " true "} {
		in := goodCreate()
		assert.Nil(t, p.PreContactCreate(env, drFrame(`<domainrobot:strict>`+v+`</domainrobot:strict>`), &in), v)
	}
	in := goodCreate()
	rej := p.PreContactCreate(env, drFrame(`<domainrobot:strict>yes</domainrobot:strict>`), &in)
	require.NotNil(t, rej)
	assert.Equal(t, result.CodeParamSyntax, rej.Code)
	assert.Contains(t, rej.Reason, "[internetx.domainrobot.strict] strict must be a boolean (true, false, 1 or 0)")
	assert.Nil(t, p.PreContactCreate(env, feeFrame(``), &in))

	u := store.ContactUpdate{}
	require.NotNil(t, p.PreContactUpdate(env, drFrame(`<domainrobot:strict>x</domainrobot:strict>`), &u))
	assert.Nil(t, p.PreContactUpdate(env, drFrame(``), &u))
}

func TestInternetxStrictXSD(t *testing.T) {
	validateXSD(t, domainrobotX, []byte(`<domainrobot:contact xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:strict>true</domainrobot:strict></domainrobot:contact>`))
	validateXSD(t, domainrobotX, []byte(`<domainrobot:contact xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"/>`))
}

func TestInternetxContactCreateRules(t *testing.T) {
	p, env := inxProfile(t)
	none := feeFrame(``)
	in := goodCreate()
	assert.Nil(t, p.PreContactCreate(env, none, &in))

	in = goodCreate()
	in.Voice = nil
	rej := p.PreContactCreate(env, none, &in)
	require.NotNil(t, rej)
	assert.Equal(t, result.CodeParamMissing, rej.Code)
	assert.Contains(t, rej.Reason, "[internetx.contact.voice.required] voice is required")

	in = goodCreate()
	in.Postal[0].Addr.CC = ptr("de")
	rej = p.PreContactCreate(env, none, &in)
	require.NotNil(t, rej)
	assert.Equal(t, result.CodePolicyError, rej.Code)
	assert.Contains(t, rej.Reason, "[internetx.contact.cc.format] cc must be two upper-case letters")

	for _, e := range []string{"a@b", "ab.example", "@example.com", "a@example.", "a@@example.com"} {
		in = goodCreate()
		in.Email = ptr(e)
		rej = p.PreContactCreate(env, none, &in)
		require.NotNil(t, rej, e)
		assert.Equal(t, result.CodePolicyError, rej.Code)
		assert.Contains(t, rej.Reason, "[internetx.contact.email.format] email must look like local@domain.tld")
	}
}

func TestInternetxContactUpdateRules(t *testing.T) {
	p, env := inxProfile(t)
	none := feeFrame(``)
	assert.Nil(t, p.PreContactUpdate(env, none, &store.ContactUpdate{}))

	u := store.ContactUpdate{Chg: &store.ContactChange{Voice: &store.PhoneChange{Clear: true}}}
	rej := p.PreContactUpdate(env, none, &u)
	require.NotNil(t, rej)
	assert.Equal(t, result.CodePolicyError, rej.Code)
	assert.Contains(t, rej.Reason, "[internetx.contact.voice.required] voice cannot be removed")

	u = store.ContactUpdate{Chg: &store.ContactChange{Postal: []store.PostalInfoInput{{Addr: &store.AddrInput{CC: ptr("at")}}}}}
	rej = p.PreContactUpdate(env, none, &u)
	require.NotNil(t, rej)
	assert.True(t, strings.Contains(rej.Reason, "[internetx.contact.cc.format]"))

	u = store.ContactUpdate{Chg: &store.ContactChange{Email: ptr("bad")}}
	rej = p.PreContactUpdate(env, none, &u)
	require.NotNil(t, rej)
	assert.Contains(t, rej.Reason, "[internetx.contact.email.format]")

	u = store.ContactUpdate{Chg: &store.ContactChange{Email: ptr("a@example.com"), Voice: &store.PhoneChange{Phone: store.Phone{Number: "+1.2"}}}}
	assert.Nil(t, p.PreContactUpdate(env, none, &u))
}
