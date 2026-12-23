//go:build unit

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeDomainrobotTransfer(t *testing.T) {
	var d DomainrobotTransfer
	err := DecodeExtension(inxFrame(`<domainrobot:domaintransfer xmlns:domainrobot="`+NSDomainrobot+`" xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`+
		`<domainrobot:ns><domain:hostObj> ns1.other.net </domain:hostObj><domain:hostObj>ns2.other.net</domain:hostObj></domainrobot:ns>`+
		`<domainrobot:registrant> reg-1 </domainrobot:registrant>`+
		`<domainrobot:contact type="admin">adm-1</domainrobot:contact><domainrobot:contact type="tech">tec-1</domainrobot:contact>`+
		`<domainrobot:nsEntry>ns3.other.net</domainrobot:nsEntry></domainrobot:domaintransfer>`), "domaintransfer", NSDomainrobot, &d)
	require.NoError(t, err)
	require.Len(t, d.NS, 1)
	assert.Equal(t, []string{"ns1.other.net", "ns2.other.net"}, d.NS[0].HostObj)
	assert.Equal(t, []string{"reg-1"}, d.Registrant)
	require.Len(t, d.Contact, 2)
	assert.Equal(t, "tech", d.Contact[1].Type)
	assert.Equal(t, []string{"ns3.other.net"}, d.NSEntry)
	assert.Empty(t, d.Extra)

	var h DomainrobotTransfer
	require.NoError(t, DecodeExtension(inxFrame(`<domainrobot:domaintransfer xmlns:domainrobot="`+NSDomainrobot+`" xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`+
		`<domainrobot:ns><domain:hostAttr><domain:hostName>a.other.net</domain:hostName><domain:hostAddr ip="v4">192.0.2.1</domain:hostAddr></domain:hostAttr></domainrobot:ns>`+
		`<domainrobot:bogus/></domainrobot:domaintransfer>`), "domaintransfer", NSDomainrobot, &h))
	require.Len(t, h.NS[0].HostAttr, 1)
	assert.Equal(t, "a.other.net", h.NS[0].HostAttr[0].HostName)
	require.Len(t, h.Extra, 1)
	assert.Equal(t, "bogus", h.Extra[0].XMLName.Local)
}

func TestDecodeDomainrobotNackReason(t *testing.T) {
	var d DomainrobotDomain
	require.NoError(t, DecodeExtension(inxFrame(`<domainrobot:domain xmlns:domainrobot="`+NSDomainrobot+`"><domainrobot:nackReason> 3 </domainrobot:nackReason></domainrobot:domain>`), "domain", NSDomainrobot, &d))
	require.NotNil(t, d.NackReason)
	assert.Equal(t, "3", *d.NackReason)
	var e DomainrobotDomain
	require.NoError(t, DecodeExtension(inxFrame(`<domainrobot:domain xmlns:domainrobot="`+NSDomainrobot+`"/>`), "domain", NSDomainrobot, &e))
	assert.Nil(t, e.NackReason)
}
