//go:build unit

package eppsim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const inxDomNS = "urn:ietf:params:xml:ns:domain-1.0"

func inxTransferXML(inner string) string {
	return `<domainrobot:domaintransfer xmlns:domainrobot="` + inxDR + `" xmlns:domain="` + inxDomNS + `">` + inner + `</domainrobot:domaintransfer>`
}

const inxGoodTransfer = `<domainrobot:ns><domain:hostObj>ns1.other.net</domain:hostObj><domain:hostObj>ns2.other.net</domain:hostObj></domainrobot:ns>` +
	`<domainrobot:registrant>rb-con1</domainrobot:registrant><domainrobot:contact type="tech">rb-con2</domainrobot:contact>` +
	`<domainrobot:nsEntry>ns9.other.net</domainrobot:nsEntry>`

// inxTransferFrame is a transfer op frame for example.com with an optional extension element.
func inxTransferFrame(op, pw, ext, clTRID string) string {
	body := "<domain:name>example.com</domain:name>"
	if pw != "" {
		body += "<domain:authInfo><domain:pw>" + pw + "</domain:pw></domain:authInfo>"
	}
	s := `<transfer op="` + op + `"><domain:transfer xmlns:domain="` + domNS + `">` + body + `</domain:transfer></transfer>`
	if ext != "" {
		s += "<extension>" + ext + "</extension>"
	}
	return eppCmd(s, clTRID)
}

func inxNack(v string) string {
	return `<domainrobot:domain xmlns:domainrobot="` + inxDR + `"><domainrobot:nackReason>` + v + `</domainrobot:nackReason></domainrobot:domain>`
}

// inxTransferEnv starts an internetx server with example.com owned by reg-a and gaining-side objects owned by reg-b.
func inxTransferEnv(t *testing.T, mod func(*Config)) (*Server, func(string) string, func(string) string) {
	t.Helper()
	cfg := inxCfg(t)
	if mod != nil {
		mod(&cfg)
	}
	s, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	for _, id := range []string{"rb-con1", "rb-con2"} {
		require.Contains(t, b(validContact(id, "BC-"+id)), `code="1000"`)
	}
	for i, h := range []string{"ns1.other.net", "ns2.other.net"} {
		require.Contains(t, b(hostCreate(h, "BH-"+string(rune('0'+i)))), `code="1000"`)
	}
	return s, a, b
}

func TestInternetxTransferExtAppliedWire(t *testing.T) {
	cases := map[string]struct {
		mod     func(*Config)
		finish  func(s *Server, a, b func(string) string)
		request string
	}{
		"explicit approve": {
			mod: func(c *Config) { c.TransferWindow = time.Hour },
			finish: func(_ *Server, a, _ func(string) string) {
				assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "A-1")), `code="1000"`)
			},
			request: `code="1001"`,
		},
		"auto approve": {
			mod:     func(c *Config) { c.TransferWindow = 15 * time.Second },
			finish:  func(s *Server, _, _ func(string) string) { s.Clock().Advance(16 * time.Second) },
			request: `code="1001"`,
		},
		"pending action gate": {
			mod: func(c *Config) { c.PendingActions = "transfer"; c.TransferWindow = 15 * time.Second },
			finish: func(s *Server, _, _ func(string) string) {
				require.NoError(t, s.ApprovePending("", "example.com"))
				s.Clock().Advance(16 * time.Second)
			},
			request: `code="1001"`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, a, b := inxTransferEnv(t, tc.mod)
			got := b(inxTransferFrame("request", "pw-ex", inxTransferXML(inxGoodTransfer), "X-1"))
			assert.Contains(t, got, tc.request)
			tc.finish(s, a, b)
			info := b(domInfo("example.com", "", "", "I-1"))
			assert.Contains(t, info, `<domain:clID>reg-b</domain:clID>`)
			assert.Contains(t, info, `<domain:registrant>rb-con1</domain:registrant>`)
			assert.Contains(t, info, `<domain:contact type="tech">rb-con2</domain:contact>`)
			assert.Contains(t, info, `<domain:hostObj>ns1.other.net</domain:hostObj>`)
			assert.Contains(t, info, `<domain:hostObj>ns2.other.net</domain:hostObj>`)
		})
	}
}

func TestInternetxTransferExtImmediateAndSkipWire(t *testing.T) {
	s, a, b := inxTransferEnv(t, func(c *Config) { c.TransferWindow = time.Hour })
	_ = s
	// the gaining registrar deletes the referenced registrant before completion: the part is skipped
	require.Contains(t, b(inxTransferFrame("request", "pw-ex", inxTransferXML(inxGoodTransfer), "X-1")), `code="1001"`)
	require.Contains(t, b(objCmd("contact", "delete", "<contact:id>rb-con1</contact:id>", "CD-1")), `code="1000"`)
	assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "A-1")), `code="1000"`)
	info := b(domInfo("example.com", "", "", "I-1"))
	assert.Contains(t, info, `<domain:clID>reg-b</domain:clID>`)
	assert.Contains(t, info, `<domain:registrant>`+testRegistrant+`</domain:registrant>`)
	assert.Contains(t, info, `<domain:hostObj>ns2.other.net</domain:hostObj>`)
}

func TestInternetxTransferExtValidationWire(t *testing.T) {
	_, _, b := inxTransferEnv(t, func(c *Config) { c.TransferWindow = time.Hour })
	cases := []struct {
		name, inner, code string
	}{
		{"unexpected child", `<domainrobot:bogus/>`, "2001"},
		{"text", `oops`, "2001"},
		{"duplicate registrant", `<domainrobot:registrant>abc</domainrobot:registrant><domainrobot:registrant>abd</domainrobot:registrant>`, "2001"},
		{"duplicate ns", `<domainrobot:ns><domain:hostObj>a.b.net</domain:hostObj></domainrobot:ns><domainrobot:ns><domain:hostObj>c.b.net</domain:hostObj></domainrobot:ns>`, "2001"},
		{"short registrant", `<domainrobot:registrant>ab</domainrobot:registrant>`, "2005"},
		{"long registrant", `<domainrobot:registrant>` + strings.Repeat("x", 17) + `</domainrobot:registrant>`, "2005"},
		{"contact type", `<domainrobot:contact type="owner">abc</domainrobot:contact>`, "2005"},
		{"host syntax", `<domainrobot:ns><domain:hostObj>bad..name</domain:hostObj></domainrobot:ns>`, "2005"},
		{"addr syntax", `<domainrobot:ns><domain:hostAttr><domain:hostName>a.b.net</domain:hostName><domain:hostAddr ip="v4">nope</domain:hostAddr></domain:hostAttr></domainrobot:ns>`, "2005"},
		{"missing objects are fine", `<domainrobot:registrant>nobody</domainrobot:registrant><domainrobot:ns><domain:hostObj>gone.b.net</domain:hostObj></domainrobot:ns>`, "1001"},
	}
	for i, tc := range cases {
		if tc.code == "1001" {
			continue // exercised last: it leaves a pending transfer behind
		}
		got := b(inxTransferFrame("request", "pw-ex", inxTransferXML(tc.inner), "V-"+string(rune('a'+i))))
		assert.Contains(t, got, `code="`+tc.code+`"`, tc.name)
		assert.Contains(t, got, "[internetx.transfer.domaintransfer]", tc.name)
	}
	got := b(inxTransferFrame("request", "pw-ex", inxTransferXML(cases[len(cases)-1].inner), "V-z"))
	assert.Contains(t, got, `code="1001"`)
}

func TestInternetxTransferNackReasonWire(t *testing.T) {
	for _, v := range []string{"1", "6"} {
		_, a, b := inxTransferEnv(t, func(c *Config) { c.TransferWindow = time.Hour })
		require.Contains(t, b(inxTransferFrame("request", "pw-ex", "", "X-1")), `code="1001"`)
		got := a(inxTransferFrame("reject", "", inxNack(v), "R-1"))
		assert.Contains(t, got, `code="1000"`, v)
		poll := b(pollFrame("req", "", "P-1"))
		assert.Contains(t, poll, `Transfer requested.`)
		id := strings.Split(strings.Split(poll, `id="`)[1], `"`)[0]
		require.Contains(t, b(pollFrame("ack", id, "P-2")), `code="1000"`)
		assert.Contains(t, b(pollFrame("req", "", "P-3")), `Transfer rejected. (nackReason `+v+`)`)
	}
	for _, v := range []string{"0", "7", "x", ""} {
		_, a, b := inxTransferEnv(t, func(c *Config) { c.TransferWindow = time.Hour })
		require.Contains(t, b(inxTransferFrame("request", "pw-ex", "", "X-1")), `code="1001"`)
		got := a(inxTransferFrame("reject", "", inxNack(v), "R-1"))
		assert.Contains(t, got, `code="2005"`, v)
		assert.Contains(t, got, "[internetx.transfer.nackreason]")
	}
	// absent: unchanged text
	_, a, b := inxTransferEnv(t, func(c *Config) { c.TransferWindow = time.Hour })
	require.Contains(t, b(inxTransferFrame("request", "pw-ex", "", "X-1")), `code="1001"`)
	require.Contains(t, a(inxTransferFrame("reject", "", "", "R-1")), `code="1000"`)
	for range 2 {
		poll := b(pollFrame("req", "", "P-1"))
		if strings.Contains(poll, "Transfer rejected.") {
			assert.NotContains(t, poll, "nackReason")
			return
		}
		id := strings.Split(strings.Split(poll, `id="`)[1], `"`)[0]
		require.Contains(t, b(pollFrame("ack", id, "P-2")), `code="1000"`)
	}
	t.Fatal("no reject poll message")
}

func TestOtherProfilesIgnoreDomainrobotTransferWire(t *testing.T) {
	for _, prof := range []string{"", "nicat"} {
		var codes []string
		for _, ext := range []string{"", inxTransferXML(`<domainrobot:bogus/>`) + inxNack("99")} {
			cfg := fixedCfg(t)
			cfg.RegistryProfile = prof
			cfg.TransferWindow = time.Hour
			_, _, conn := transferFixture(t, cfg)
			a, b := conn("reg-a"), conn("reg-b")
			seedExample(t, a)
			codes = append(codes, code(b(inxTransferFrame("request", "pw-ex", ext, "X-1"))))
		}
		assert.Equal(t, codes[0], codes[1], "profile %q", prof)
		assert.NotContains(t, codes[0], "2001")
	}
}

func code(s string) string {
	i := strings.Index(s, `code="`)
	if i < 0 {
		return ""
	}
	return s[i : i+11]
}
