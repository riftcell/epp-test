//go:build unit

package eppsim

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statefulAddr starts a default-mode (stateful) server.
func statefulAddr(t *testing.T, cfg Config) string {
	t.Helper()
	return startServer(t, New(cfg))
}

func loginAs(id, pw, clTRID string) string {
	return eppCmd(`<login><clID>`+id+`</clID><pw>`+pw+`</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>`+domNS+`</objURI></svcs></login>`, clTRID)
}

// loggedInConn returns a connection already logged in.
func loggedInConn(t *testing.T, addr string) net.Conn {
	t.Helper()
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginFrame("L-0")), `code="1000"`)
	return c
}

func expectClosed(t *testing.T, c net.Conn) {
	t.Helper()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(time.Second)))
	_, err := c.Read(make([]byte, 1))
	require.Error(t, err)
	assert.True(t, isClosedErr(err), "expected closed connection, got %v", err)
}

func TestStatefulIsDefault(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	got := roundTrip(t, c, domainInfo("S-1"))
	assert.Equal(t, `<?xml version="1.0" encoding="UTF-8" standalone="no"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="2002"><msg>Command use error</msg><extValue><value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:undef>domain:info</epp:undef></value><reason>login required</reason></extValue></result><trID><clTRID>S-1</clTRID><svTRID>mock-1</svTRID></trID></response></epp>`, got)
}

func TestPreLoginRejected(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	frames := []string{
		objCmd("domain", "check", objBody("domain", "check"), "P-1"),
		objCmd("contact", "create", objBody("contact", "create"), "P-2"),
		objCmd("host", "info", objBody("host", "info"), "P-3"),
		eppCmd(`<poll op="req"/>`, "P-4"),
		logoutFrame("P-5"),
	}
	for _, f := range frames {
		assert.Contains(t, roundTrip(t, c, f), `code="2002"`)
	}
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
}

func TestSecondLogin2002(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	assert.Contains(t, roundTrip(t, c, loginAs("a", "p", "L-1")), `code="1000"`)
	got := roundTrip(t, c, loginAs("a", "p", "L-2"))
	assert.Contains(t, got, `code="2002"`)
	assert.Contains(t, got, `<reason>already logged in; send logout first</reason>`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "D-1")), `code="1000"`)
}

func TestLogout1500Closes(t *testing.T) {
	c := loggedInConn(t, statefulAddr(t, Config{}))
	got := roundTrip(t, c, logoutFrame("O-1"))
	assert.Contains(t, got, `code="1500"`)
	assert.Contains(t, got, "Command completed successfully; ending session")
	assert.Contains(t, got, "<clTRID>O-1</clTRID>")
	expectClosed(t, c)
}

func TestPHPSmokeTranscript(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	login := roundTrip(t, c, `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login>
<clID>any-user</clID><pw>any-password</pw>
<options><version>1.0</version><lang>en</lang></options>
<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs>
</login><clTRID>php-1</clTRID></command></epp>`)
	assert.Contains(t, login, `code="1000"`)
	check := roundTrip(t, c, `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check>
<domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
<domain:name>example.com</domain:name></domain:check>
</check><clTRID>php-2</clTRID></command></epp>`)
	assert.Contains(t, check, `code="1000"`)
	assert.Contains(t, check, `avail="1"`)
	assert.Contains(t, check, `<clTRID>php-2</clTRID>`)
	logout := roundTrip(t, c, `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><logout/>
<clTRID>php-3</clTRID></command></epp>`)
	assert.Contains(t, logout, `code="1500"`)
	expectClosed(t, c)
}

func TestDistinctClIDs(t *testing.T) {
	addr := statefulAddr(t, Config{})
	for _, id := range []string{"reg-a", "reg-b"} {
		c := dialServer(t, addr)
		assert.Contains(t, roundTrip(t, c, loginAs(id, "any-pw", "L-1")), `code="1000"`)
	}
}

func TestMalformedStateful(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	frames := []string{`<epp><command><clTRID>M-1</clTRID><info>`, "hello world", "", "<foo/>"}
	for i, f := range frames {
		got := roundTrip(t, c, f)
		assert.Contains(t, got, `code="2001"`, f)
		assert.Contains(t, got, "<msg>Command syntax error</msg>")
		assert.Equal(t, i == 0, strings.Contains(got, "<clTRID>M-1</clTRID>"), f)
	}
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
}

func TestUnknownCommandStateful(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	got := roundTrip(t, c, eppCmd(`<foo/>`, "U-1"))
	assert.Contains(t, got, `code="2000"`)
	assert.Contains(t, got, `<clTRID>U-1</clTRID>`)
	assert.Contains(t, got, `<epp:undef>foo</epp:undef>`)
	require.Contains(t, roundTrip(t, c, loginFrame("L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<foo/>`, "U-1")), `code="2000"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<check/>`, "U-2")), `code="2001"`)
}

func TestUnknownObjectNamespaceStateful(t *testing.T) {
	c := loggedInConn(t, statefulAddr(t, Config{}))
	got := roundTrip(t, c, `<epp><command><info><domain:info><domain:name>a.example</domain:name></domain:info></info><clTRID>U-1</clTRID></command></epp>`)
	assert.Contains(t, got, `code="2307"`)
	assert.Contains(t, got, `<epp:undef>domain</epp:undef>`)
	assert.Contains(t, got, `<clTRID>U-1</clTRID>`)
}

func TestPollStateful(t *testing.T) {
	c := loggedInConn(t, statefulAddr(t, Config{}))
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "Q-1"))
	assert.Contains(t, got, `code="1300"`)
	assert.Contains(t, got, "Command completed successfully; no messages")
	got = roundTrip(t, c, eppCmd(`<poll op="ack" msgID="7"/>`, "Q-2"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>7</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="ack"/>`, "Q-3")), `code="2003"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="bogus"/>`, "Q-4")), `code="2001"`)
}

func TestLoginValidationStateful(t *testing.T) {
	addr := statefulAddr(t, Config{})
	c := dialServer(t, addr)
	badVer := eppCmd(`<login><clID>u</clID><pw>p</pw><options><version>2.0</version><lang>en</lang></options><svcs><objURI>`+domNS+`</objURI></svcs></login>`, "V-1")
	assert.Contains(t, roundTrip(t, c, badVer), `code="2100"`)
	assert.Contains(t, roundTrip(t, c, loginFrame("V-2")), `code="1000"`)

	c = dialServer(t, addr)
	badLang := eppCmd(`<login><clID>u</clID><pw>p</pw><options><version>1.0</version><lang>de</lang></options><svcs><objURI>`+domNS+`</objURI></svcs></login>`, "V-3")
	assert.Contains(t, roundTrip(t, c, badLang), `code="2102"`)

	c = dialServer(t, addr)
	got := roundTrip(t, c, eppCmd(`<login><pw>p</pw></login>`, "V-4"))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, `<epp:undef>clID</epp:undef>`)

	c = dialServer(t, addr)
	noOpts := eppCmd(`<login><clID>u</clID><pw>p</pw><svcs><objURI>`+domNS+`</objURI></svcs></login>`, "V-5")
	assert.Contains(t, roundTrip(t, c, noOpts), `code="1000"`)
}

func TestClTRIDStateful(t *testing.T) {
	c := loggedInConn(t, statefulAddr(t, Config{}))
	assert.Contains(t, roundTrip(t, c, domainInfo("a&amp;b&lt;c")), `<clTRID>a&amp;b&lt;c</clTRID>`)
	assert.NotContains(t, roundTrip(t, c, domainInfo("")), `<clTRID>`)
	empty := eppCmd(`<info><domain:info xmlns:domain="`+domNS+`"><domain:name>a.example</domain:name></domain:info></info>`, "")
	empty = strings.Replace(empty, "</command>", "<clTRID></clTRID></command>", 1)
	assert.NotContains(t, roundTrip(t, c, empty), `<clTRID>`)
	assert.Contains(t, roundTrip(t, c, objCmd("domain", "check", objBody("domain", "check"), "C-9")), `<clTRID>C-9</clTRID>`)
}

func TestSvTRIDIncrements(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	frames := []string{domainInfo("1"), loginFrame("2"), domainInfo("3"), eppCmd(`<foo/>`, "4"), domainInfo("5")}
	for i, f := range frames {
		got := roundTrip(t, c, f)
		assert.Contains(t, got, "<svTRID>mock-"+string(rune('1'+i))+"</svTRID>")
	}
}

func TestStatefulGuard(t *testing.T) {
	c := dialServer(t, statefulAddr(t, Config{}))
	got := roundTrip(t, c, guardFrames()["doctype"])
	assert.Contains(t, got, `code="2001"`)
	assert.Contains(t, got, `<extValue>`)
	assert.Contains(t, got, `<epp:undef>doctype</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
}

func TestMaxCheckNamesStateful(t *testing.T) {
	c := loggedInConn(t, statefulAddr(t, Config{Limits: Limits{MaxCheckNames: 2}}))
	three := objCmd("domain", "check", `<domain:name>a.example</domain:name><domain:name>b.example</domain:name><domain:name>c.example</domain:name>`, "N-1")
	got := roundTrip(t, c, three)
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `<epp:undef>3</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, objCmd("domain", "check", ``, "N-2")), `code="2003"`)
}
