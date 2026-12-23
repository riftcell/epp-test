//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	secDNSNS = "urn:ietf:params:xml:ns:secDNS-1.1"
	unknown1 = "urn:example:unknown-1.0"
)

func loginFull(id, pw, newPW string, objURIs, extURIs []string, clTRID string) string {
	body := `<login><clID>` + id + `</clID><pw>` + pw + `</pw>`
	if newPW != "" {
		body += `<newPW>` + newPW + `</newPW>`
	}
	body += `<options><version>1.0</version><lang>en</lang></options><svcs>`
	for _, u := range objURIs {
		body += `<objURI>` + u + `</objURI>`
	}
	if len(extURIs) > 0 {
		body += `<svcExtension>`
		for _, u := range extURIs {
			body += `<extURI>` + u + `</extURI>`
		}
		body += `</svcExtension>`
	}
	return eppCmd(body+`</svcs></login>`, clTRID)
}

func strictAuthCfg() Config {
	return Config{Auth: AuthConfig{Strict: true, Users: map[string]string{"reg-a": "pw-for-test-a"}}}
}

func domLogin(id, pw, newPW, clTRID string) string {
	return loginFull(id, pw, newPW, []string{domNS}, nil, clTRID)
}

func TestStrictAuthWrongPasswordThenRetry(t *testing.T) {
	c := dialServer(t, statefulAddr(t, strictAuthCfg()))
	got := roundTrip(t, c, domLogin("reg-a", "wrong", "", "A-1"))
	assert.Contains(t, got, `code="2200"`)
	assert.Contains(t, got, `<msg>Authentication error</msg>`)
	assert.Contains(t, got, `<reason>invalid clID or password</reason>`)
	assert.Contains(t, roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "A-2")), `code="1000"`)
}

func TestStrictAuthUnknownID(t *testing.T) {
	c := dialServer(t, statefulAddr(t, strictAuthCfg()))
	got := roundTrip(t, c, domLogin("reg-z", "pw-for-test-a", "", "A-3"))
	assert.Contains(t, got, `code="2200"`)
	assert.Contains(t, got, `<reason>invalid clID or password</reason>`)
}

func TestStrictAuthNewPW(t *testing.T) {
	addr := statefulAddr(t, strictAuthCfg())
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "pw-new", "N-1")), `code="1000"`)
	c2 := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c2, domLogin("reg-a", "pw-for-test-a", "", "N-2")), `code="2200"`)
	assert.Contains(t, roundTrip(t, c2, domLogin("reg-a", "pw-new", "", "N-3")), `code="1000"`)
}

func TestDefaultAuthNewPWIgnored(t *testing.T) {
	addr := statefulAddr(t, Config{})
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, domLogin("u", "pw-orig", "pw-other", "D-1")), `code="1000"`)
	c2 := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c2, domLogin("u", "pw-orig", "", "D-2")), `code="1000"`)
}

func TestStrictServicesLoginUnknownObjURI(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{StrictServices: true}))
	got := roundTrip(t, c, loginFull("u", "p", "", []string{unknown1}, nil, "S-1"))
	assert.Contains(t, got, `code="2307"`)
	assert.Contains(t, got, `<epp:undef>`+unknown1+`</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, domainInfo("S-2")), `code="2002"`)
}

func TestStrictServicesLoginExtURI(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{StrictServices: true}))
	got := roundTrip(t, c, loginFull("u", "p", "", []string{domNS}, []string{"urn:example:ext-1.0"}, "S-3"))
	assert.Contains(t, got, `code="2307"`)
	assert.Contains(t, got, `<epp:undef>urn:example:ext-1.0</epp:undef>`)
}

func TestStrictServicesLoginOfferedExtURI(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{StrictServices: true}))
	got := roundTrip(t, c, loginFull("u", "p", "", []string{domNS}, []string{secDNSNS}, "S-3b"))
	assert.Contains(t, got, `code="1000"`)
}

func TestStrictServicesUndeclaredObjectNamespace(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{StrictServices: true}))
	assert.Contains(t, roundTrip(t, c, domLogin("u", "p", "", "S-4")), `code="1000"`)
	got := roundTrip(t, c, objCmd("contact", "info", objBody("contact", "info"), "S-5"))
	assert.Contains(t, got, `code="2307"`)
	assert.Contains(t, got, `<epp:undef>`+conNS+`</epp:undef>`)
	assert.Contains(t, got, `<reason>object namespace not declared at login</reason>`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "S-6")), `code="1000"`)
}

const extInfo = `<command><check><domain:check xmlns:domain="` + domNS + `"><domain:name>a.example</domain:name></domain:check></check>` +
	`<extension><x:foo xmlns:x="urn:example:ext-1.0"/></extension><clTRID>X-1</clTRID></command>`

func extFrame() string { return xmlDecl + `<epp xmlns="` + eppNS + `">` + extInfo + `</epp>` }

func TestStrictServicesUndeclaredExtension(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{StrictServices: true}))
	assert.Contains(t, roundTrip(t, c, domLogin("u", "p", "", "S-7")), `code="1000"`)
	got := roundTrip(t, c, extFrame())
	assert.Contains(t, got, `code="2103"`)
	assert.Contains(t, got, `<epp:undef>urn:example:ext-1.0</epp:undef>`)
}

func TestStrictServicesPollNotChecked(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{StrictServices: true}))
	assert.Contains(t, roundTrip(t, c, domLogin("u", "p", "", "S-8")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="req"/>`, "S-9")), `code="1300"`)
}

func TestNonStrictServicesRecordOnly(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	assert.Contains(t, roundTrip(t, c, loginFull("u", "p", "", []string{unknown1}, []string{secDNSNS}, "N-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, validContact("CID-N2", "N-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, extFrame()), `code="1000"`)
}
