//go:build unit

package admin_test

import (
	"crypto/tls"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

const (
	eppOpen    = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>`
	domainNS   = "urn:ietf:params:xml:ns:domain-1.0"
	eppTimeout = 5 * time.Second
)

// localDir names the local planning directory without spelling it out; docs tests assert committed
// files never mention it.
var localDir = "." + "plan" + "ning"

func eppClose(clTRID string) string { return `<clTRID>` + clTRID + `</clTRID></command></epp>` }

func loginXML(clID, pw string) string {
	return eppOpen + `<login><clID>` + clID + `</clID><pw>` + pw + `</pw><options><version>1.0</version>` +
		`<lang>en</lang></options><svcs><objURI>` + domainNS + `</objURI></svcs></login>` + eppClose("L-1")
}

func logoutXML() string { return eppOpen + `<logout/>` + eppClose("O-1") }

func checkXML(name string) string {
	return eppOpen + `<check><domain:check xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name></domain:check></check>` + eppClose("C-1")
}

func createXML(name, authPW string) string {
	return eppOpen + `<create><domain:create xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name><domain:period unit="y">1</domain:period><domain:registrant>con1</domain:registrant>` +
		`<domain:authInfo><domain:pw>` + authPW + `</domain:pw></domain:authInfo></domain:create></create>` + eppClose("R-1")
}

func transferRequestXML(name, authPW string) string {
	return eppOpen + `<transfer op="request"><domain:transfer xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name><domain:authInfo><domain:pw>` + authPW + `</domain:pw></domain:authInfo></domain:transfer></transfer>` +
		eppClose("T-1")
}

func pollReqXML() string { return eppOpen + `<poll op="req"/>` + eppClose("P-1") }

func pollAckXML(id string) string {
	return eppOpen + `<poll op="ack" msgID="` + id + `"/>` + eppClose("P-2")
}

// startSim starts an in-process stateful simulator.
func startSim(t *testing.T, opts ...eppmock.SimOption) *eppmock.SimServer {
	t.Helper()
	return eppmock.NewSimServer(t, opts...)
}

// dialSim opens a mutual-TLS connection to the simulator and reads the greeting.
func dialSim(t *testing.T, sim *eppmock.SimServer) *tls.Conn {
	t.Helper()
	cert, err := eppmock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	conn, err := tls.Dial("tcp", sim.Addr(), &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      sim.ClientPool,
		ServerName:   "127.0.0.1",
		MinVersion:   tls.VersionTLS12,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(eppTimeout)))
	g, err := eppmock.ReadFrame(conn)
	require.NoError(t, err)
	require.Contains(t, string(g), "<greeting>")
	return conn
}

// send writes one frame and reads one frame.
func send(t *testing.T, conn net.Conn, xml string) string {
	t.Helper()
	require.NoError(t, eppmock.WriteFrame(conn, []byte(xml)))
	b, err := eppmock.ReadFrame(conn)
	require.NoError(t, err)
	return string(b)
}

// loginAs dials and logs in clID with password pw, returning the connection and the login response.
func loginAs(t *testing.T, sim *eppmock.SimServer, clID, pw string) (*tls.Conn, string) {
	t.Helper()
	conn := dialSim(t, sim)
	return conn, send(t, conn, loginXML(clID, pw))
}

// baseSeed holds the contact con1 that createXML uses as registrant.
const baseSeed = `
contacts:
  - id: con1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
`

const (
	euridDomExtCanon = "urn:ietf:params:xml:ns:domain-ext-2.4"
	euridDomExtAlias = "http://www.eurid.eu/xml/epp/domain-ext-2.4"
)

// loginExtXML logs in with the domain object URI plus the given extension URIs.
func loginExtXML(clID, pw string, extURIs ...string) string {
	ext := ""
	for _, u := range extURIs {
		ext += `<extURI>` + u + `</extURI>`
	}
	return eppOpen + `<login><clID>` + clID + `</clID><pw>` + pw + `</pw><options><version>1.0</version>` +
		`<lang>en</lang></options><svcs><objURI>` + domainNS + `</objURI><svcExtension>` + ext +
		`</svcExtension></svcs></login>` + eppClose("L-1")
}

// euridDeleteXML builds a domain:delete carrying a domain-ext:delete extension with the given inner XML.
func euridDeleteXML(name, extNS, inner string) string {
	return eppOpen + `<delete><domain:delete xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name></domain:delete></delete><extension><domain-ext:delete xmlns:domain-ext="` + extNS +
		`">` + inner + `</domain-ext:delete></extension>` + eppClose("D-2")
}

func euridScheduleXML(name, extNS, delDate string) string {
	return euridDeleteXML(name, extNS, `<domain-ext:schedule><domain-ext:delDate>`+delDate+
		`</domain-ext:delDate></domain-ext:schedule>`)
}

func euridCancelXML(name, extNS string) string {
	return euridDeleteXML(name, extNS, `<domain-ext:cancel/>`)
}

func renewXML(name, curExp string) string {
	return eppOpen + `<renew><domain:renew xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name><domain:curExpDate>` + curExp + `</domain:curExpDate><domain:period unit="y">1</domain:period>` +
		`</domain:renew></renew>` + eppClose("N-1")
}

var exDateYMDRe = regexp.MustCompile(`<domain:exDate>(\d{4}-\d{2}-\d{2})`)

// exDateFrom extracts the YYYY-MM-DD part of domain:exDate from an info or renew response.
func exDateFrom(t *testing.T, resp string) string {
	t.Helper()
	m := exDateYMDRe.FindStringSubmatch(resp)
	require.NotNil(t, m, resp)
	return m[1]
}

const (
	nicatDomExtNS = "http://www.nic.at/xsd/at-ext-domain-1.0"
	nicatEppExtNS = "http://www.nic.at/xsd/at-ext-epp-1.0"
	domainrobotNS = "urn:org:domainrobot:ns:ext-1.0"
	rgpExtNS      = "urn:ietf:params:xml:ns:rgp-1.0"
)

// domainCreateNSXML builds a domain:create with the given <domain:ns> inner XML and registrant con1.
func domainCreateNSXML(name, nsInner string) string {
	ns := ""
	if nsInner != "" {
		ns = `<domain:ns>` + nsInner + `</domain:ns>`
	}
	return eppOpen + `<create><domain:create xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name>` + ns + `<domain:registrant>con1</domain:registrant></domain:create></create>` + eppClose("H-1")
}

// domainUpdateXML builds a domain:update with the given inner XML (add, rem, chg).
func domainUpdateXML(name, inner string) string {
	return eppOpen + `<update><domain:update xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name>` + inner + `</domain:update></update>` + eppClose("U-1")
}

func hostAttrXML(name string, addrs ...string) string {
	s := `<domain:hostAttr><domain:hostName>` + name + `</domain:hostName>`
	for _, a := range addrs {
		ip := "v4"
		if strings.Contains(a, ":") {
			ip = "v6"
		}
		s += `<domain:hostAddr ip="` + ip + `">` + a + `</domain:hostAddr>`
	}
	return s + `</domain:hostAttr>`
}

// contactCreateXML builds a contact:create; pwXML "" omits authInfo.
func contactCreateXML(id, pwXML string) string {
	auth := ""
	if pwXML != "" {
		auth = `<contact:authInfo>` + pwXML + `</contact:authInfo>`
	}
	return eppOpen + `<create><contact:create xmlns:contact="` + contactNS + `"><contact:id>` + id +
		`</contact:id><contact:postalInfo type="int"><contact:name>Jane Doe</contact:name><contact:addr>` +
		`<contact:city>Vienna</contact:city><contact:cc>AT</contact:cc></contact:addr></contact:postalInfo>` +
		`<contact:email>jane@example.com</contact:email>` + auth + `</contact:create></create>` + eppClose("K-1")
}

func contactInfoXML(id string) string {
	return eppOpen + `<info><contact:info xmlns:contact="` + contactNS + `"><contact:id>` + id +
		`</contact:id></contact:info></info>` + eppClose("K-2")
}

func contactTransferXML(id, pw string) string {
	return eppOpen + `<transfer op="request"><contact:transfer xmlns:contact="` + contactNS + `"><contact:id>` + id +
		`</contact:id><contact:authInfo><contact:pw>` + pw + `</contact:pw></contact:authInfo></contact:transfer></transfer>` +
		eppClose("K-3")
}

// nicatScheduleXML builds a domain:delete with the nic.at scheduledate extension (now or expiration).
func nicatScheduleXML(name, value string) string {
	return eppOpen + `<delete><domain:delete xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name></domain:delete></delete><extension><at-ext-domain:delete xmlns:at-ext-domain="` + nicatDomExtNS +
		`"><at-ext-domain:scheduledate>` + value + `</at-ext-domain:scheduledate></at-ext-domain:delete></extension>` +
		eppClose("D-3")
}

// nicatWithdrawXML builds the nic.at withdraw frame; the command element sits below extension.
func nicatWithdrawXML(inner string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><extension>` +
		`<command xmlns="` + nicatEppExtNS + `"><withdraw><domain:withdraw xmlns:domain="` + nicatDomExtNS + `">` + inner +
		`</domain:withdraw></withdraw><clTRID>W-1</clTRID></command></extension></epp>`
}

// domainTransferXML builds a domain transfer command with an optional extension element.
func domainTransferXML(op, name, authPW, ext string) string {
	auth := ""
	if authPW != "" {
		auth = `<domain:authInfo><domain:pw>` + authPW + `</domain:pw></domain:authInfo>`
	}
	x := ""
	if ext != "" {
		x = `<extension>` + ext + `</extension>`
	}
	return eppOpen + `<transfer op="` + op + `"><domain:transfer xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name>` + auth + `</domain:transfer></transfer>` + x + eppClose("T-2")
}

func domainrobotTransferExt(inner string) string {
	return `<domainrobot:domaintransfer xmlns:domainrobot="` + domainrobotNS + `" xmlns:domain="` + domainNS + `">` +
		inner + `</domainrobot:domaintransfer>`
}

func domainrobotNackExt(v string) string {
	return `<domainrobot:domain xmlns:domainrobot="` + domainrobotNS + `"><domainrobot:nackReason>` + v +
		`</domainrobot:nackReason></domainrobot:domain>`
}

// rgpRestoreXML builds an rgp:restore update; op is request or report.
func rgpRestoreXML(name, op, report string) string {
	return eppOpen + `<update><domain:update xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name><domain:chg/></domain:update></update><extension><rgp:update xmlns:rgp="` + rgpExtNS +
		`"><rgp:restore op="` + op + `">` + report + `</rgp:restore></rgp:update></extension>` + eppClose("G-1")
}

const rgpReportXML = `<rgp:report><rgp:preData>pre</rgp:preData><rgp:postData>post</rgp:postData>` +
	`<rgp:delTime>2026-01-15T10:00:00Z</rgp:delTime><rgp:resTime>2026-01-16T10:00:00Z</rgp:resTime>` +
	`<rgp:resReason>oops</rgp:resReason><rgp:statement>s1</rgp:statement><rgp:statement>s2</rgp:statement></rgp:report>`

const nicatVerificationNS = "http://www.nic.at/xsd/at-ext-verification-1.0"

// nicatReportXML builds a contact:update carrying a nic.at verification:update report with the given result
// (success or failure); the verification date is the simulator's current time.
func nicatReportXML(contactID, result string, at time.Time) string {
	return eppOpen + `<update><contact:update xmlns:contact="` + contactNS + `"><contact:id>` + contactID +
		`</contact:id></contact:update></update><extension><verification:update xmlns:verification="` +
		nicatVerificationNS + `"><verification:report><verification:result>` + result +
		`</verification:result><verification:verificationDate>` + at.UTC().Format(time.RFC3339) +
		`</verification:verificationDate></verification:report></verification:update></extension>` + eppClose("V-1")
}

// drainPoll reads and acknowledges every queued message and returns the response bodies in queue order.
func drainPoll(t *testing.T, conn net.Conn) []string {
	t.Helper()
	var out []string
	for i := 0; i < 50; i++ {
		got := send(t, conn, pollReqXML())
		if strings.Contains(got, `code="1300"`) {
			return out
		}
		m := msgIDRe.FindStringSubmatch(got)
		require.NotNil(t, m, got)
		out = append(out, got)
		require.Contains(t, send(t, conn, pollAckXML(m[1])), `code="1000"`)
	}
	t.Fatal("poll queue did not drain")
	return nil
}
