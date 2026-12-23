//go:build unit

// Package testdata holds the good and bad EPP frames used to qualify the schema validator.
package testdata

const (
	hdr    = `<?xml version="1.0" encoding="UTF-8"?>`
	eppNS  = `xmlns="urn:ietf:params:xml:ns:epp-1.0"`
	domNS  = `xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"`
	hostNS = `xmlns:host="urn:ietf:params:xml:ns:host-1.0"`
	contNS = `xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"`
	secNS  = `xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1"`
	rgpNS  = `xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"`
	feeNS  = `xmlns:fee="urn:ietf:params:xml:ns:epp:fee-1.0"`
	robNS  = `xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"`
	unkNS  = `xmlns:ex="urn:example:unknown-1.0"`

	cmdOpen  = hdr + `<epp ` + eppNS + `><command>`
	cmdClose = `<clTRID>ABC-12345</clTRID></command></epp>`
	rspOpen  = hdr + `<epp ` + eppNS + `><response><result code="1000"><msg>Command completed successfully</msg></result>`
	trID     = `<trID><clTRID>ABC-12345</clTRID><svTRID>54322-XYZ</svTRID></trID>`
	rspClose = trID + `</response></epp>`

	secCreateExt = `<extension><secDNS:create ` + secNS + `><secDNS:dsData><secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>49FD46E6C4B45C55D4AC</secDNS:digest></secDNS:dsData></secDNS:create></extension>`

	domainCreateBody = `<domain:name>example.com</domain:name><domain:period unit="y">1</domain:period>` +
		`<domain:registrant>C1234</domain:registrant><domain:authInfo><domain:pw>2fooBAR</domain:pw></domain:authInfo>`
)

// Good is a named valid frame and its direction ("request" or "response").
type Frame struct {
	Name string
	Dir  string
	XML  string
}

// Good frames must validate.
var Good = []Frame{
	{"domain-create-secdns", "request", cmdOpen + `<create><domain:create ` + domNS + `>` + domainCreateBody + `</domain:create></create>` + secCreateExt + cmdClose},
	{"host-create", "request", cmdOpen + `<create><host:create ` + hostNS + `><host:name>ns1.example.com</host:name><host:addr ip="v4">192.0.2.2</host:addr></host:create></create>` + cmdClose},
	{"contact-create", "request", cmdOpen + `<create><contact:create ` + contNS + `><contact:id>sh8013</contact:id>` +
		`<contact:postalInfo type="int"><contact:name>John Doe</contact:name><contact:addr><contact:street>123 Example Dr.</contact:street><contact:city>Dulles</contact:city><contact:cc>US</contact:cc></contact:addr></contact:postalInfo>` +
		`<contact:email>jdoe@example.com</contact:email><contact:authInfo><contact:pw>2fooBAR</contact:pw></contact:authInfo></contact:create></create>` + cmdClose},
	{"fee-check", "request", cmdOpen + `<check><domain:check ` + domNS + `><domain:name>example.com</domain:name></domain:check></check><extension><fee:check ` + feeNS + `><fee:currency>USD</fee:currency><fee:command name="create"><fee:period unit="y">1</fee:period></fee:command></fee:check></extension>` + cmdClose},
	{"domainrobot-authinfo1", "response", rspOpen + `<resData><domainrobot:authinfo1 ` + robNS + `><domainrobot:name>example.com</domainrobot:name></domainrobot:authinfo1></resData>` + rspClose},
	{"domain-info-rgp", "response", rspOpen + `<resData><domain:infData ` + domNS + `><domain:name>example.com</domain:name><domain:roid>EXAMPLE1-REP</domain:roid><domain:status s="pendingDelete"/><domain:clID>ClientX</domain:clID></domain:infData></resData>` +
		`<extension><rgp:infData ` + rgpNS + `><rgp:rgpStatus s="redemptionPeriod"/></rgp:infData></extension>` + rspClose},
	{"fee-chkdata", "response", rspOpen + `<resData><domain:chkData ` + domNS + `><domain:cd><domain:name avail="1">example.com</domain:name></domain:cd></domain:chkData></resData>` +
		`<extension><fee:chkData ` + feeNS + `><fee:currency>USD</fee:currency><fee:cd><fee:objID>example.com</fee:objID><fee:command name="create"><fee:fee>10.00</fee:fee></fee:command></fee:cd></fee:chkData></extension>` + rspClose},
	{"hello", "request", hdr + `<epp ` + eppNS + `><hello/></epp>`},
	{"domain-update-ns-rem", "request", cmdOpen + `<update><domain:update ` + domNS + `><domain:name>example.com</domain:name><domain:rem><domain:ns><domain:hostObj>ns1.example.com</domain:hostObj></domain:ns></domain:rem></domain:update></update>` + cmdClose},
}

// Bad frames must be rejected; Element is the expected offending local name ("" = any).
var Bad = []struct {
	Name    string
	Dir     string
	Element string
	XML     string
}{
	{"domain-create-out-of-order", "request", "", cmdOpen + `<create><domain:create ` + domNS + `><domain:period unit="y">1</domain:period><domain:name>example.com</domain:name><domain:registrant>C1234</domain:registrant><domain:authInfo><domain:pw>2fooBAR</domain:pw></domain:authInfo></domain:create></create>` + cmdClose},
	{"host-create-empty-name", "request", "name", cmdOpen + `<create><host:create ` + hostNS + `><host:name></host:name></host:create></create>` + cmdClose},
	{"registrant-too-long-after-unescape", "request", "registrant", cmdOpen + `<create><domain:create ` + domNS + `><domain:name>example.com</domain:name><domain:registrant>a&amp;b&lt;cdefghijklmnopqrs</domain:registrant><domain:authInfo><domain:pw>2fooBAR</domain:pw></domain:authInfo></domain:create></create>` + cmdClose},
	{"secdns-keytag-range", "request", "keyTag", cmdOpen + `<create><domain:create ` + domNS + `>` + domainCreateBody + `</domain:create></create><extension><secDNS:create ` + secNS + `><secDNS:dsData><secDNS:keyTag>99999999</secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>49FD46E6C4B45C55D4AC</secDNS:digest></secDNS:dsData></secDNS:create></extension>` + cmdClose},
	{"response-missing-trid", "response", "", hdr + `<epp ` + eppNS + `><response><result code="1000"><msg>ok</msg></result></response></epp>`},
	{"domain-update-empty-rem-ns", "request", "ns", cmdOpen + `<update><domain:update ` + domNS + `><domain:name>example.com</domain:name><domain:rem><domain:ns></domain:ns></domain:rem></domain:update></update>` + cmdClose},
	{"host-update-empty-rem-addr", "request", "addr", cmdOpen + `<update><host:update ` + hostNS + `><host:name>ns1.example.com</host:name><host:rem><host:addr ip="v4"></host:addr></host:rem></host:update></update>` + cmdClose},
	{"response-in-request-direction", "request", "response", rspOpen + rspClose},
}

// Malformed frames are not well-formed XML.
var Malformed = []string{
	cmdOpen + `<create><host:create ` + hostNS + `><host:name>a&b.example.com</host:name></host:create></create>` + cmdClose,
	cmdOpen + `<create><host:create ` + hostNS + `><host:name>a<b</host:name></host:create></create>` + cmdClose,
	hdr + `<!DOCTYPE epp [<!ENTITY x "y">]><epp ` + eppNS + `><hello/></epp>`,
	hdr + `<epp ` + eppNS + `><hello></epp>`,
}

// Canary is a password that must never appear in an Issue.Reason.
const Canary = "Canary-Pw-9x-is-far-too-long-for-the-schema"

// LoginBadPW is a login whose pw violates the schema length facet.
const LoginBadPW = cmdOpen + `<login><clID>ClientX</clID><pw>` + Canary + `</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login>` + cmdClose

// Unknown-namespace frames. Each must validate with Skipped = urn:example:unknown-1.0.
const (
	UnknownExtRequest = cmdOpen + `<create><host:create ` + hostNS + `><host:name>ns1.example.com</host:name></host:create></create><extension><ex:thing ` + unkNS + `><ex:a>1</ex:a></ex:thing></extension>` + cmdClose
	UnknownExtMixed   = cmdOpen + `<create><domain:create ` + domNS + `>` + domainCreateBody + `</domain:create></create>` + `<extension><ex:thing ` + unkNS + `/>` + `<secDNS:create ` + secNS + `><secDNS:dsData><secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>49FD46E6C4B45C55D4AC</secDNS:digest></secDNS:dsData></secDNS:create></extension>` + cmdClose
	UnknownResData    = rspOpen + `<resData><ex:thing ` + unkNS + `><ex:a>1</ex:a></ex:thing></resData>` + rspClose
	// FeeBadType is a known-namespace extension with an invalid value: it must still fail.
	FeeBadType = cmdOpen + `<check><domain:check ` + domNS + `><domain:name>example.com</domain:name></domain:check></check><extension><fee:check ` + feeNS + `><fee:currency>USD</fee:currency><fee:command name="bogus"/></fee:check></extension>` + cmdClose
)
