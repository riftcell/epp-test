//go:build unit

package xml_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	xml "github.com/riftcell/epp-test/internal/xmlns"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
)

// TestDomainCreateMarshalPrefix verifies that marshaling a DomainCreateCommand
// via internal/xmlns produces the correct domain: namespace prefix and does
// NOT produce the ns0: prefix that encoding/xml would emit (Go issue #48821).
func TestDomainCreateMarshalPrefix(t *testing.T) {
	cmd := eppxml.DomainCreateCommand{
		Name:        "example.com",
		Registrant:  "REG1",
		Nameservers: []string{"ns1.example.com"},
		AuthInfo:    &eppxml.AuthInfo{PW: "abc123"},
		Period:      &eppxml.Period{Unit: "y", Value: 1},
	}

	out, err := xml.Marshal(cmd)
	require.NoError(t, err, "xml.Marshal should not fail on DomainCreateCommand")

	outStr := string(out)
	assert.True(t, strings.Contains(outStr, "domain:create"),
		"marshaled output must contain 'domain:create', got: %s", outStr)
	assert.False(t, strings.Contains(outStr, "ns0:"),
		"marshaled output must NOT contain 'ns0:' prefix (Go issue #48821), got: %s", outStr)
}

// TestEPPEnvelopeMarshalPrefixes verifies that marshaling a full EPPEnvelope wrapping
// a DomainCreateCommand produces both epp:epp and domain:create prefixes.
func TestEPPEnvelopeMarshalPrefixes(t *testing.T) {
	cmd := &eppxml.DomainCreateCommand{
		Name:       "example.com",
		Registrant: "CONTACT-1",
		AuthInfo:   &eppxml.AuthInfo{PW: "pw123"},
	}

	env := eppxml.EPPEnvelope{
		Command: &eppxml.EPPCommand{
			Create: &eppxml.Create{Domain: cmd},
			ClTRID: "test-0001",
		},
	}

	out, err := xml.Marshal(env)
	require.NoError(t, err, "xml.Marshal should not fail on EPPEnvelope")

	outStr := string(out)
	assert.True(t, strings.Contains(outStr, "epp:epp"),
		"envelope output must contain 'epp:epp', got: %s", outStr)
	assert.True(t, strings.Contains(outStr, "domain:create"),
		"envelope output must contain 'domain:create', got: %s", outStr)
	assert.False(t, strings.Contains(outStr, "ns0:"),
		"envelope output must NOT contain 'ns0:' prefix, got: %s", outStr)
}

// greetingFixture is a minimal but valid EPP greeting XML, as sent by a real server.
// SvID, version, lang, objURI, and svcExtension elements match RFC 5730 §2.4.
const greetingFixture = `<?xml version="1.0" encoding="UTF-8"?>
<epp:greeting xmlns:epp="urn:ietf:params:xml:ns:epp-1.0">
  <epp:svID>Example EPP Server</epp:svID>
  <epp:svcMenu>
    <epp:version>1.0</epp:version>
    <epp:lang>en</epp:lang>
    <epp:objURI>urn:ietf:params:xml:ns:domain-1.0</epp:objURI>
    <epp:objURI>urn:ietf:params:xml:ns:contact-1.0</epp:objURI>
    <epp:objURI>urn:ietf:params:xml:ns:host-1.0</epp:objURI>
    <epp:svcExtension>
      <epp:extURI>urn:ietf:params:xml:ns:rgp-1.0</epp:extURI>
      <epp:extURI>urn:ietf:params:xml:ns:secDNS-1.1</epp:extURI>
    </epp:svcExtension>
  </epp:svcMenu>
</epp:greeting>`

// TestGreetingUnmarshal verifies that unmarshaling a server greeting XML fixture
// into the Greeting struct correctly populates the SvcMenu fields.
func TestGreetingUnmarshal(t *testing.T) {
	var g eppxml.Greeting
	err := xml.Unmarshal([]byte(greetingFixture), &g)
	require.NoError(t, err, "xml.Unmarshal should not fail on greeting fixture")

	require.NotEmpty(t, g.SvcMenu.Version, "SvcMenu.Version must not be empty")
	assert.Contains(t, g.SvcMenu.Version, "1.0",
		"SvcMenu.Version must contain '1.0'")

	require.NotNil(t, g.SvcMenu.SvcExtension, "SvcMenu.SvcExtension must not be nil")
	require.NotEmpty(t, g.SvcMenu.SvcExtension.ExtURI,
		"SvcMenu.SvcExtension.ExtURI must not be empty")
}

// chkDataFixture is a minimal domain:chkData XML response body, as returned inside
// <epp:resData> for a domain:check command.
const chkDataFixture = `<domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
  <domain:cd>
    <domain:name avail="1">example.com</domain:name>
  </domain:cd>
  <domain:cd>
    <domain:name avail="0">taken.com</domain:name>
  </domain:cd>
</domain:chkData>`

// TestDomainCheckResponseUnmarshal verifies that unmarshaling a domain:chkData fixture
// into DomainCheckResponse correctly parses the avail attribute as a bool.
func TestDomainCheckResponseUnmarshal(t *testing.T) {
	var resp eppxml.DomainCheckResponse
	err := xml.Unmarshal([]byte(chkDataFixture), &resp)
	require.NoError(t, err, "xml.Unmarshal should not fail on chkData fixture")

	require.Len(t, resp.Results, 2, "expected 2 check results")

	assert.Equal(t, "example.com", resp.Results[0].Name.Value)
	assert.True(t, resp.Results[0].Name.Avail,
		"example.com should be available (avail=1)")

	assert.Equal(t, "taken.com", resp.Results[1].Name.Value)
	assert.False(t, resp.Results[1].Name.Avail,
		"taken.com should not be available (avail=0)")
}

// TestCommandWrappersRFC5730 verifies that every object command is emitted
// inside its RFC 5730 section 2.9 wrapper and that the simulator's command
// parser classifies the resulting frame correctly.
func TestCommandWrappersRFC5730(t *testing.T) {
	cmds := func(c eppxml.EPPCommand) eppxml.EPPEnvelope {
		c.ClTRID = "T1"
		return eppxml.EPPEnvelope{Command: &c}
	}
	rows := []struct {
		obj, op string
		env     eppxml.EPPEnvelope
		targets int
	}{
		{"domain", "check", cmds(eppxml.EPPCommand{Check: &eppxml.Check{Domain: &eppxml.DomainCheckCommand{Names: []string{"a.example", "b.example"}}}}), 2},
		{"contact", "check", cmds(eppxml.EPPCommand{Check: &eppxml.Check{Contact: &eppxml.ContactCheckCommand{IDs: []string{"c1", "c2", "c3"}}}}), 3},
		{"host", "check", cmds(eppxml.EPPCommand{Check: &eppxml.Check{Host: &eppxml.HostCheckCommand{Names: []string{"ns1.a.example"}}}}), 1},
		{"domain", "create", cmds(eppxml.EPPCommand{Create: &eppxml.Create{Domain: &eppxml.DomainCreateCommand{Name: "a.example"}}}), 0},
		{"contact", "create", cmds(eppxml.EPPCommand{Create: &eppxml.Create{Contact: &eppxml.ContactCreateCommand{ID: "c1"}}}), 0},
		{"host", "create", cmds(eppxml.EPPCommand{Create: &eppxml.Create{Host: &eppxml.HostCreateCommand{Name: "ns1.a.example"}}}), 0},
		{"domain", "info", cmds(eppxml.EPPCommand{Info: &eppxml.Info{Domain: &eppxml.DomainInfoCommand{Name: eppxml.DomainInfoName{Value: "a.example"}}}}), 0},
		{"contact", "info", cmds(eppxml.EPPCommand{Info: &eppxml.Info{Contact: &eppxml.ContactInfoCommand{ID: "c1"}}}), 0},
		{"host", "info", cmds(eppxml.EPPCommand{Info: &eppxml.Info{Host: &eppxml.HostInfoCommand{Name: "ns1.a.example"}}}), 0},
		{"domain", "update", cmds(eppxml.EPPCommand{Update: &eppxml.Update{Domain: &eppxml.DomainUpdateCommand{Name: "a.example"}}}), 0},
		{"contact", "update", cmds(eppxml.EPPCommand{Update: &eppxml.Update{Contact: &eppxml.ContactUpdateCommand{ID: "c1"}}}), 0},
		{"host", "update", cmds(eppxml.EPPCommand{Update: &eppxml.Update{Host: &eppxml.HostUpdateCommand{Name: "ns1.a.example"}}}), 0},
		{"domain", "delete", cmds(eppxml.EPPCommand{Delete: &eppxml.Delete{Domain: &eppxml.DomainDeleteCommand{Name: "a.example"}}}), 0},
		{"contact", "delete", cmds(eppxml.EPPCommand{Delete: &eppxml.Delete{Contact: &eppxml.ContactDeleteCommand{ID: "c1"}}}), 0},
		{"host", "delete", cmds(eppxml.EPPCommand{Delete: &eppxml.Delete{Host: &eppxml.HostDeleteCommand{Name: "ns1.a.example"}}}), 0},
		{"domain", "renew", cmds(eppxml.EPPCommand{Renew: &eppxml.Renew{Domain: &eppxml.DomainRenewCommand{Name: "a.example", CurExpDate: "2027-01-01"}}}), 0},
	}
	for _, r := range rows {
		t.Run(r.obj+":"+r.op, func(t *testing.T) {
			out, err := xml.Marshal(r.env)
			require.NoError(t, err)
			s := string(out)
			assert.Contains(t, s, "<epp:"+r.op+">")
			assert.Contains(t, s, "</"+r.obj+":"+r.op+"></epp:"+r.op+"><epp:clTRID>T1</epp:clTRID>")
			res := command.Parse(out)
			assert.Equal(t, r.obj+":"+r.op, res.Name, s)
			assert.False(t, res.Legacy)
			assert.False(t, res.Malformed)
			if r.op == "check" {
				assert.Equal(t, r.targets, res.Targets)
			}
		})
	}

	t.Run("renew curExpDate", func(t *testing.T) {
		with, err := xml.Marshal(cmds(eppxml.EPPCommand{Renew: &eppxml.Renew{Domain: &eppxml.DomainRenewCommand{Name: "a.example", CurExpDate: "2027-01-01"}}}))
		require.NoError(t, err)
		assert.Contains(t, string(with), "<domain:curExpDate>2027-01-01</domain:curExpDate>")
		without, err := xml.Marshal(cmds(eppxml.EPPCommand{Renew: &eppxml.Renew{Domain: &eppxml.DomainRenewCommand{Name: "a.example"}}}))
		require.NoError(t, err)
		assert.NotContains(t, string(without), "curExpDate")
	})

	t.Run("extension sibling", func(t *testing.T) {
		env := cmds(eppxml.EPPCommand{
			Create:    &eppxml.Create{Domain: &eppxml.DomainCreateCommand{Name: "a.example"}},
			Extension: &eppxml.RawExtension{Inner: []byte("<x/>")},
		})
		out, err := xml.Marshal(env)
		require.NoError(t, err)
		assert.Contains(t, string(out), "</epp:create><epp:extension>")
	})
}

// TestExtValueRoundTrip reads both extValue shapes: the schema-valid element child and legacy bare text.
func TestExtValueRoundTrip(t *testing.T) {
	const ns = `xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"`
	for name, in := range map[string]string{
		"element child": `<epp:result ` + ns + ` code="2303"><epp:msg>m</epp:msg><epp:extValue><epp:value><epp:undef>ghost</epp:undef></epp:value><epp:reason>no such</epp:reason></epp:extValue></epp:result>`,
		"legacy text":   `<epp:result ` + ns + ` code="2303"><epp:msg>m</epp:msg><epp:extValue><epp:value>ghost</epp:value><epp:reason>no such</epp:reason></epp:extValue></epp:result>`,
	} {
		t.Run(name, func(t *testing.T) {
			var r eppxml.Result
			require.NoError(t, xml.Unmarshal([]byte(in), &r))
			assert.Equal(t, 2303, r.Code)
			assert.Equal(t, "no such", r.Reason)
			assert.Equal(t, eppxml.ExtValueText("ghost"), r.Value)
		})
	}
}
