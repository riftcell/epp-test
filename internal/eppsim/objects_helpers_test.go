//go:build unit

package eppsim

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// validContactBody returns a contact:create body meeting the RFC 5733 minimum plus org/street/pc/voice.
func validContactBody(id string) string {
	return `<contact:id>` + id + `</contact:id><contact:postalInfo type="int"><contact:name>Jane Doe</contact:name><contact:org>Example Org</contact:org><contact:addr><contact:street>1 Main St</contact:street><contact:city>Berlin</contact:city><contact:pc>10115</contact:pc><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo><contact:voice x="12">+49.301234567</contact:voice><contact:email>jane@example.com</contact:email><contact:authInfo><contact:pw>s3cret-pw</contact:pw></contact:authInfo>`
}

func validContact(id, clTRID string) string {
	return objCmd("contact", "create", validContactBody(id), clTRID)
}

func contactInfo(id, pw, clTRID string) string {
	body := `<contact:id>` + id + `</contact:id>`
	if pw != "" {
		body += `<contact:authInfo><contact:pw>` + pw + `</contact:pw></contact:authInfo>`
	}
	return objCmd("contact", "info", body, clTRID)
}

func contactUpdate(id, inner, clTRID string) string {
	return objCmd("contact", "update", `<contact:id>`+id+`</contact:id>`+inner, clTRID)
}

func contactCheck(id, clTRID string) string {
	return objCmd("contact", "check", `<contact:id>`+id+`</contact:id>`, clTRID)
}

func hostCreate(name, clTRID string, addrs ...string) string {
	var sb strings.Builder
	sb.WriteString(`<host:name>` + name + `</host:name>`)
	for _, a := range addrs {
		ip := "v4"
		if strings.Contains(a, ":") {
			ip = "v6"
		}
		sb.WriteString(`<host:addr ip="` + ip + `">` + a + `</host:addr>`)
	}
	return objCmd("host", "create", sb.String(), clTRID)
}

func hostUpdate(name, inner, clTRID string) string {
	return objCmd("host", "update", "<host:name>"+name+"</host:name>"+inner, clTRID)
}

func hostInfo(name, clTRID string) string {
	return objCmd("host", "info", "<host:name>"+name+"</host:name>", clTRID)
}

func hostCheck(name, clTRID string) string {
	return objCmd("host", "check", "<host:name>"+name+"</host:name>", clTRID)
}

func replaceOnce(s, old, repl string) string { return strings.Replace(s, old, repl, 1) }

const testRegistrant = "regc1"

// domCreate builds a domain:create with the shared test registrant.
func domCreate(name, clTRID string) string {
	return objCmd("domain", "create", "<domain:name>"+name+"</domain:name><domain:registrant>"+testRegistrant+"</domain:registrant>", clTRID)
}

// domCreateNS builds a domain:create with hostObj nameservers.
func domCreateNS(name, clTRID string, hosts ...string) string {
	var sb strings.Builder
	sb.WriteString("<domain:name>" + name + "</domain:name>")
	if len(hosts) > 0 {
		sb.WriteString("<domain:ns>")
		for _, h := range hosts {
			sb.WriteString("<domain:hostObj>" + h + "</domain:hostObj>")
		}
		sb.WriteString("</domain:ns>")
	}
	sb.WriteString("<domain:registrant>" + testRegistrant + "</domain:registrant>")
	return objCmd("domain", "create", sb.String(), clTRID)
}

// ensureRegistrant creates the shared registrant contact (idempotent).
func ensureRegistrant(t *testing.T, c net.Conn) {
	t.Helper()
	got := roundTrip(t, c, validContact(testRegistrant, "RC-0"))
	require.True(t, strings.Contains(got, `code="1000"`) || strings.Contains(got, `code="2302"`), got)
}

// domInfo builds a domain:info; hosts "" omits the attribute, pw "" omits authInfo.
func domInfo(name, hosts, pw, clTRID string) string {
	attr := ""
	if hosts != "" {
		attr = ` hosts="` + hosts + `"`
	}
	body := "<domain:name" + attr + ">" + name + "</domain:name>"
	if pw != "" {
		body += "<domain:authInfo><domain:pw>" + pw + "</domain:pw></domain:authInfo>"
	}
	return objCmd("domain", "info", body, clTRID)
}

func domUpdate(name, inner, clTRID string) string {
	return objCmd("domain", "update", "<domain:name>"+name+"</domain:name>"+inner, clTRID)
}

// domRenew builds a domain:renew; curExp "" omits curExpDate, period "" omits period.
func domRenew(name, curExp, period, unit, clTRID string) string {
	body := "<domain:name>" + name + "</domain:name>"
	if curExp != "" {
		body += "<domain:curExpDate>" + curExp + "</domain:curExpDate>"
	}
	if period != "" {
		body += `<domain:period unit="` + unit + `">` + period + "</domain:period>"
	}
	return objCmd("domain", "renew", body, clTRID)
}

func domDelete(name, clTRID string) string {
	return objCmd("domain", "delete", "<domain:name>"+name+"</domain:name>", clTRID)
}

// domCreatePW builds a domain:create with the shared registrant and an explicit authInfo.
func domCreatePW(name, pw, clTRID string) string {
	return objCmd("domain", "create", "<domain:name>"+name+"</domain:name><domain:registrant>"+testRegistrant+
		"</domain:registrant><domain:authInfo><domain:pw>"+pw+"</domain:pw></domain:authInfo>", clTRID)
}

// domTransfer builds <transfer op="op"><domain:transfer>; op "" omits the attribute, pw "" omits authInfo,
// period "" omits period.
func domTransfer(name, op, pw, period, unit, clTRID string) string {
	body := "<domain:name>" + name + "</domain:name>"
	if period != "" {
		body += `<domain:period unit="` + unit + `">` + period + "</domain:period>"
	}
	if pw != "" {
		body += "<domain:authInfo><domain:pw>" + pw + "</domain:pw></domain:authInfo>"
	}
	attr := ""
	if op != "" {
		attr = ` op="` + op + `"`
	}
	return eppCmd("<transfer"+attr+`><domain:transfer xmlns:domain="`+domNS+`">`+body+"</domain:transfer></transfer>", clTRID)
}

// pollFrame builds <poll op="op" msgID="id"/>; msgID "" omits the attribute.
func pollFrame(op, msgID, clTRID string) string {
	attr := ""
	if msgID != "" {
		attr = ` msgID="` + msgID + `"`
	}
	return eppCmd(`<poll op="`+op+`"`+attr+`/>`, clTRID)
}
