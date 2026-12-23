//go:build unit

package command

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func frameFor(op, ns, prefix, body string) []byte {
	if prefix == "" {
		return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><` + op + `><` + op + ` xmlns="` + ns + `">` + body + `</` + op + `></` + op + `><clTRID>T</clTRID></command></epp>`)
	}
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><` + op + `><` + prefix + `:` + op + ` xmlns:` + prefix + `="` + ns + `">` + body + `</` + prefix + `:` + op + `></` + op + `></command></epp>`)
}

// pfx rewrites a template using "P:" markers into the given prefix form.
func pfx(prefix, tmpl string) string {
	out := ""
	for i := 0; i < len(tmpl); i++ {
		if i+1 < len(tmpl) && tmpl[i] == '@' && tmpl[i+1] == ':' {
			if prefix != "" {
				out += prefix + ":"
			}
			i++
			continue
		}
		out += string(tmpl[i])
	}
	return out
}

func TestDecodeContactCreateAllForms(t *testing.T) {
	tmpl := `<@:id>  C1 
</@:id><@:postalInfo type="loc"><@:name>N</@:name></@:postalInfo><@:voice x="1234">+1.7035555555</@:voice><@:email>a@b.c</@:email>`
	var first *ContactCreate
	for _, p := range []string{"contact", "d", ""} {
		var got ContactCreate
		require.NoError(t, DecodeObject(frameFor("create", NSContact, p, pfx(p, tmpl)), "create", NSContact, &got))
		assert.Equal(t, "C1", got.ID)
		require.NotNil(t, got.Voice)
		assert.Equal(t, E164{X: "1234", Number: "+1.7035555555"}, *got.Voice)
		assert.Nil(t, got.Fax)
		if first == nil {
			first = &got
		} else {
			assert.Equal(t, *first, got)
		}
	}
}

func TestDecodeContactUpdateChg(t *testing.T) {
	var got ContactUpdate
	b := `<contact:id>C1</contact:id><contact:chg><contact:voice/><contact:postalInfo type="loc"><contact:name>X</contact:name></contact:postalInfo></contact:chg>`
	require.NoError(t, DecodeObject(frameFor("update", NSContact, "contact", b), "update", NSContact, &got))
	require.NotNil(t, got.Chg)
	require.NotNil(t, got.Chg.Voice)
	assert.Equal(t, "", got.Chg.Voice.Number)
	require.Len(t, got.Chg.PostalInfo, 1)
	assert.NotNil(t, got.Chg.PostalInfo[0].Name)
	assert.Nil(t, got.Chg.PostalInfo[0].Org)
	assert.Nil(t, got.Chg.PostalInfo[0].Addr)
	assert.Nil(t, got.Add)
}

func TestDecodeContactInfoAuth(t *testing.T) {
	var got ContactInfo
	b := `<contact:id>C1</contact:id><contact:authInfo><contact:pw>x</contact:pw></contact:authInfo>`
	require.NoError(t, DecodeObject(frameFor("info", NSContact, "contact", b), "info", NSContact, &got))
	require.NotNil(t, got.AuthInfo)
	require.NotNil(t, got.AuthInfo.PW)
	assert.Equal(t, "x", *got.AuthInfo.PW)
}

func TestDecodeHost(t *testing.T) {
	var c HostCreate
	b := `<host:name>ns1.example.com</host:name><host:addr ip="v4">192.0.2.1</host:addr><host:addr ip="v4">192.0.2.2</host:addr><host:addr ip="v6">2001:db8::1</host:addr>`
	require.NoError(t, DecodeObject(frameFor("create", NSHost, "host", b), "create", NSHost, &c))
	require.Len(t, c.Addr, 3)
	assert.Equal(t, "v6", c.Addr[2].IP)
	assert.Equal(t, "192.0.2.1", c.Addr[0].Value)

	var u HostUpdate
	b = `<host:name>a.example</host:name><host:chg><host:name>new.example</host:name></host:chg>`
	require.NoError(t, DecodeObject(frameFor("update", NSHost, "host", b), "update", NSHost, &u))
	require.NotNil(t, u.Chg)
	require.NotNil(t, u.Chg.Name)
	assert.Equal(t, "new.example", *u.Chg.Name)
}

func TestDecodeDomainCreate(t *testing.T) {
	var d DomainCreate
	b := `<domain:name>x.example</domain:name><domain:period unit="m">6</domain:period>`
	require.NoError(t, DecodeObject(frameFor("create", NSDomain, "domain", b), "create", NSDomain, &d))
	require.NotNil(t, d.Period)
	assert.Equal(t, "m", d.Period.Unit)
	assert.Equal(t, "6", d.Period.Value)
}

func TestDecodeObjectNoPayload(t *testing.T) {
	var c ContactCreate
	err := DecodeObject(frameFor("create", NSHost, "host", `<host:name>x</host:name>`), "create", NSContact, &c)
	assert.True(t, errors.Is(err, ErrNoPayload))
}

func TestDecodeDomainCreateNSRegistrantContacts(t *testing.T) {
	var d DomainCreate
	b := `<domain:name>x.example</domain:name><domain:ns><domain:hostObj> ns1.ext.net </domain:hostObj><domain:hostObj>ns2.ext.net</domain:hostObj></domain:ns><domain:registrant> regc1 </domain:registrant><domain:contact type="admin">adm1</domain:contact><domain:contact type="tech">tech1</domain:contact>`
	require.NoError(t, DecodeObject(frameFor("create", NSDomain, "domain", b), "create", NSDomain, &d))
	require.NotNil(t, d.NS)
	assert.Equal(t, []string{"ns1.ext.net", "ns2.ext.net"}, d.NS.HostObj)
	require.NotNil(t, d.Registrant)
	assert.Equal(t, "regc1", *d.Registrant)
	assert.Equal(t, []DomainContactRef{{"admin", "adm1"}, {"tech", "tech1"}}, d.Contact)

	var h DomainCreate
	b = `<domain:name>x.example</domain:name><domain:ns><domain:hostAttr><domain:hostName>ns1.x.net</domain:hostName></domain:hostAttr></domain:ns>`
	require.NoError(t, DecodeObject(frameFor("create", NSDomain, "domain", b), "create", NSDomain, &h))
	assert.Len(t, h.NS.HostAttr, 1)
	b = `<domain:name>x.example</domain:name><domain:ns><domain:hostAttr><domain:hostName>ns1.example.at</domain:hostName><domain:hostAddr ip="v6"> 2001:db8::1 </domain:hostAddr></domain:hostAttr></domain:ns>`
	assert.Nil(t, h.Registrant)
	var g DomainCreate
	require.NoError(t, DecodeObject(frameFor("create", NSDomain, "domain", b), "create", NSDomain, &g))
	require.Len(t, g.NS.HostAttr, 1)
	require.Len(t, g.NS.HostAttr[0].HostAddr, 1)
	assert.Equal(t, "v6", g.NS.HostAttr[0].HostAddr[0].IP)
	assert.Equal(t, "2001:db8::1", g.NS.HostAttr[0].HostAddr[0].Value)
}

func TestDecodeDomainInfo(t *testing.T) {
	var d DomainInfo
	b := `<domain:name hosts="sub">example.com</domain:name><domain:authInfo><domain:pw>pw1</domain:pw></domain:authInfo>`
	require.NoError(t, DecodeObject(frameFor("info", NSDomain, "domain", b), "info", NSDomain, &d))
	assert.Equal(t, "example.com", d.Name.Value)
	assert.Equal(t, "sub", d.Name.Hosts)
	require.NotNil(t, d.AuthInfo)
	assert.Equal(t, "pw1", *d.AuthInfo.PW)
	var e DomainInfo
	require.NoError(t, DecodeObject(frameFor("info", NSDomain, "domain", `<domain:name>example.com</domain:name>`), "info", NSDomain, &e))
	assert.Equal(t, "", e.Name.Hosts)
}

func TestDecodeDomainUpdate(t *testing.T) {
	var d DomainUpdate
	b := `<domain:name>example.com</domain:name><domain:add><domain:ns><domain:hostObj>ns1.x.net</domain:hostObj></domain:ns><domain:contact type="tech">t1</domain:contact><domain:status s="clientHold"/></domain:add><domain:rem><domain:status s="clientUpdateProhibited"/></domain:rem><domain:chg><domain:registrant> r2 </domain:registrant><domain:authInfo><domain:pw>np</domain:pw></domain:authInfo></domain:chg>`
	require.NoError(t, DecodeObject(frameFor("update", NSDomain, "domain", b), "update", NSDomain, &d))
	assert.Equal(t, []string{"ns1.x.net"}, d.Add.NS.HostObj)
	assert.Equal(t, []DomainContactRef{{"tech", "t1"}}, d.Add.Contact)
	assert.Equal(t, "clientHold", d.Add.Status[0].S)
	assert.Equal(t, "clientUpdateProhibited", d.Rem.Status[0].S)
	assert.Equal(t, "r2", *d.Chg.Registrant)
	assert.Equal(t, "np", *d.Chg.AuthInfo.PW)

	var e DomainUpdate
	b = `<domain:name>example.com</domain:name><domain:chg><domain:registrant/></domain:chg>`
	require.NoError(t, DecodeObject(frameFor("update", NSDomain, "domain", b), "update", NSDomain, &e))
	require.NotNil(t, e.Chg.Registrant)
	assert.Equal(t, "", *e.Chg.Registrant)
}

func TestDecodeDomainRenewDelete(t *testing.T) {
	var r DomainRenew
	b := `<domain:name>example.com</domain:name><domain:curExpDate>2027-01-15</domain:curExpDate><domain:period unit="y">2</domain:period>`
	require.NoError(t, DecodeObject(frameFor("renew", NSDomain, "domain", b), "renew", NSDomain, &r))
	assert.Equal(t, "2027-01-15", r.CurExpDate)
	require.NotNil(t, r.Period)
	assert.Equal(t, "y", r.Period.Unit)
	assert.Equal(t, "2", r.Period.Value)
	var d DomainDelete
	require.NoError(t, DecodeObject(frameFor("delete", NSDomain, "domain", `<domain:name> example.com </domain:name>`), "delete", NSDomain, &d))
	assert.Equal(t, "example.com", d.Name)
}

func TestDecodeDomainTransfer(t *testing.T) {
	var got DomainTransfer
	b := `<domain:name> a.example </domain:name><domain:period unit="y"> 2 </domain:period><domain:authInfo><domain:pw> s3cret </domain:pw></domain:authInfo>`
	require.NoError(t, DecodeObject(frameFor("transfer", NSDomain, "domain", b), "transfer", NSDomain, &got))
	assert.Equal(t, "a.example", got.Name)
	require.NotNil(t, got.Period)
	assert.Equal(t, "y", got.Period.Unit)
	assert.Equal(t, "2", got.Period.Value)
	require.NotNil(t, got.AuthInfo)
	require.NotNil(t, got.AuthInfo.PW)
	assert.Equal(t, "s3cret", *got.AuthInfo.PW)

	var q DomainTransfer
	require.NoError(t, DecodeObject(frameFor("transfer", NSDomain, "domain", `<domain:name>b.example</domain:name>`), "transfer", NSDomain, &q))
	assert.Equal(t, "b.example", q.Name)
	assert.Nil(t, q.Period)
	assert.Nil(t, q.AuthInfo)
}
