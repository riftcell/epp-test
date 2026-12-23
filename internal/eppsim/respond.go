package eppsim

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// EPP command elements may carry any namespace prefix (<login>, <epp:login>, ...),
// so match on the local name rather than a literal tag.
var (
	helloRe  = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?hello[\s/>]`)
	loginRe  = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?login[\s/>]`)
	logoutRe = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?logout[\s/>]`)
	clTRIDRe = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?clTRID>([^<]*)</`)
)

// xmlText makes raw request text safe to embed as XML character data.
//
// Request values arrive as raw XML text and may already hold entity references
// such as &amp;. Decoding first keeps &amp; as &amp; instead of &amp;amp;;
// xml.EscapeText then escapes <, >, &, quotes and \t\n\r. Plain identifiers
// pass through byte-identical. Text that is not valid XML character data is
// escaped as-is.
func xmlText(raw string) string {
	text := raw
	dec := xml.NewDecoder(strings.NewReader("<v>" + raw + "</v>"))
	dec.Strict = true
	var sb strings.Builder
	ok := true
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			ok = false
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 1 {
				ok = false
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			sb.Write(t)
		}
		if !ok {
			break
		}
	}
	if ok {
		text = sb.String()
	}
	var out strings.Builder
	if err := xml.EscapeText(&out, []byte(text)); err != nil {
		return ""
	}
	return out.String()
}

// clTRIDElem renders the clTRID element, or "" when clTRID is empty.
func clTRIDElem(clTRID string) string {
	if clTRID == "" {
		return ""
	}
	return "<clTRID>" + xmlText(clTRID) + "</clTRID>"
}

// greeting returns a minimal but well-formed EPP greeting frame body.
func greeting() []byte { return greetingAt(time.Now()) }

// greetingAt is greeting with an explicit svDate.
func greetingAt(now time.Time) []byte {
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<greeting>`+
			`<svID>Mock EPP Server</svID>`+
			`<svDate>%s</svDate>`+
			`<svcMenu>`+
			`<version>1.0</version>`+
			`<lang>en</lang>`+
			`<objURI>urn:ietf:params:xml:ns:domain-1.0</objURI>`+
			`<objURI>urn:ietf:params:xml:ns:contact-1.0</objURI>`+
			`<objURI>urn:ietf:params:xml:ns:host-1.0</objURI>`+
			`</svcMenu>`+
			`<dcp><access><all/></access><statement><purpose><admin/><prov/></purpose>`+
			`<recipient><ours/><public/></recipient><retention><stated/></retention></statement></dcp>`+
			`</greeting>`+
			`</epp>`,
		now.UTC().Format(time.RFC3339),
	))
}

// statefulGreetingAt is greetingAt with an svcExtension listing extURIs inserted before </svcMenu>.
// The stateless builders stay untouched so their golden bytes do not change.
// A non-empty svID replaces the server name (registry profile label).
func statefulGreetingAt(now time.Time, extURIs []string, svID string) []byte {
	g := greetingAt(now)
	if svID != "" {
		g = []byte(strings.Replace(string(g), "<svID>Mock EPP Server</svID>", "<svID>"+xmlText(svID)+"</svID>", 1))
	}
	if len(extURIs) == 0 {
		return g
	}
	var b strings.Builder
	b.WriteString("<svcExtension>")
	for _, u := range extURIs {
		b.WriteString("<extURI>" + xmlText(u) + "</extURI>")
	}
	b.WriteString("</svcExtension>")
	return []byte(strings.Replace(string(g), "</svcMenu>", b.String()+"</svcMenu>", 1))
}

// echoCltrid extracts the clTRID value from an EPP XML request.
// Returns an empty string if no clTRID is present.
func echoCltrid(xmlStr string) string {
	if m := clTRIDRe.FindStringSubmatch(xmlStr); m != nil {
		return m[1]
	}
	return ""
}

// resp1000 returns an EPP result 1000 (command completed successfully) frame body.
func (s *Server) resp1000(clTRID string) []byte {
	return s.buildResp(1000, "Command completed successfully", clTRID)
}

// resp1500 returns an EPP result 1500 (ending session) frame body.
func (s *Server) resp1500(clTRID string) []byte {
	return s.buildResp(1500, "Command completed successfully; ending session", clTRID)
}

// resp2000 returns an EPP result 2000 (unknown command) frame body.
func (s *Server) resp2000() []byte {
	return s.buildResp(2000, "Unknown command", "")
}

// buildResp constructs a standard EPP response envelope.
func (s *Server) buildResp(code int, msg, clTRID string) []byte {
	n := s.svTRID.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="%d"><msg>%s</msg></result>`+
			`<trID>%s<svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		code, msg, clTRIDElem(clTRID), n,
	))
}

// domainMismatchCreDataResp returns a domain:creData response with sentinel name
// "mismatch-sentinel.example" instead of the requested domain (D-08).
func (s *Server) domainMismatchCreDataResp(clTRID string) []byte {
	return s.domainMismatchCreDataRespAt(clTRID, time.Now(), time.Now().Add(365*24*time.Hour))
}

// domainMismatchCreDataRespAt is domainMismatchCreDataResp with explicit dates.
func (s *Server) domainMismatchCreDataRespAt(clTRID string, crDate, exDate time.Time) []byte {
	n := s.svTRID.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="1000"><msg>Command completed successfully</msg></result>`+
			`<resData>`+
			`<domain:creData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`+
			`<domain:name>mismatch-sentinel.example</domain:name>`+
			`<domain:crDate>%s</domain:crDate>`+
			`<domain:exDate>%s</domain:exDate>`+
			`</domain:creData>`+
			`</resData>`+
			`<trID>%s<svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		crDate.UTC().Format(time.RFC3339),
		exDate.UTC().Format(time.RFC3339),
		clTRIDElem(clTRID), n,
	))
}

// contactMismatchCreDataResp returns a contact:creData response with sentinel ID
// "MISMATCH-C" instead of the requested contact ID (D-08).
func (s *Server) contactMismatchCreDataResp(clTRID string) []byte {
	return s.contactMismatchCreDataRespAt(clTRID, time.Now())
}

// contactMismatchCreDataRespAt is contactMismatchCreDataResp with an explicit date.
func (s *Server) contactMismatchCreDataRespAt(clTRID string, crDate time.Time) []byte {
	n := s.svTRID.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="1000"><msg>Command completed successfully</msg></result>`+
			`<resData>`+
			`<contact:creData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0">`+
			`<contact:id>MISMATCH-C</contact:id>`+
			`<contact:crDate>%s</contact:crDate>`+
			`</contact:creData>`+
			`</resData>`+
			`<trID>%s<svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		crDate.UTC().Format(time.RFC3339),
		clTRIDElem(clTRID), n,
	))
}

// domainCheckResp builds a domain:chkData response (v1.2.2 behaviour) from the raw request text.
func (s *Server) domainCheckResp(xmlStr string) []byte {
	raw := extractDomainNames(xmlStr)
	names := make([]string, 0, len(raw))
	for _, n := range raw {
		names = append(names, xmlText(n))
	}
	return s.chkDataResp(names)
}

// domainCheckRespDecoded builds chkData from decoded names (command.Result.Names): it skips
// empty names, dedups keeping first-seen order and escapes with xml.EscapeText.
func (s *Server) domainCheckRespDecoded(names []string) []byte {
	seen := make(map[string]bool, len(names))
	escaped := make([]string, 0, len(names))
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		var sb strings.Builder
		if err := xml.EscapeText(&sb, []byte(n)); err != nil {
			continue
		}
		escaped = append(escaped, sb.String())
	}
	return s.chkDataResp(escaped)
}

// chkDataResp builds the domain:chkData response from already-escaped names, all marked
// available; an empty list yields "example.com".
func (s *Server) chkDataResp(escapedNames []string) []byte {
	if len(escapedNames) == 0 {
		escapedNames = []string{"example.com"}
	}
	var cdItems strings.Builder
	for _, name := range escapedNames {
		fmt.Fprintf(&cdItems,
			`<domain:cd><domain:name avail="1">%s</domain:name></domain:cd>`,
			name,
		)
	}

	n := s.svTRID.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="1000"><msg>Command completed successfully</msg></result>`+
			`<resData>`+
			`<domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`+
			`%s`+
			`</domain:chkData>`+
			`</resData>`+
			`<trID><svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		cdItems.String(), n,
	))
}

// extractDomainNames scans xmlStr for <domain:name ...>NAME</domain:name> patterns.
// It returns all names found, without duplicates.
func extractDomainNames(xmlStr string) []string {
	const closeTag = "</domain:name>"
	var names []string
	seen := make(map[string]bool)

	rest := xmlStr
	for {
		// Find the closing tag first to locate the name.
		endIdx := strings.Index(rest, closeTag)
		if endIdx == -1 {
			break
		}
		// Find the start of the element (opening > before the name).
		segment := rest[:endIdx]
		openIdx := strings.LastIndex(segment, ">")
		if openIdx == -1 {
			rest = rest[endIdx+len(closeTag):]
			continue
		}
		name := strings.TrimSpace(segment[openIdx+1:])
		if name != "" && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
		rest = rest[endIdx+len(closeTag):]
	}
	return names
}
