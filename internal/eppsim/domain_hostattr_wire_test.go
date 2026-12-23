//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hostAttrNS = `<domain:ns>` +
	`<domain:hostAttr><domain:hostName>ns2.other.net</domain:hostName></domain:hostAttr>` +
	`<domain:hostAttr><domain:hostName>ns1.attr.example</domain:hostName><domain:hostAddr ip="v4">192.0.2.1</domain:hostAddr><domain:hostAddr ip="v6">2001:db8::1</domain:hostAddr></domain:hostAttr>` +
	`</domain:ns>`

func attrCreate(name, nsXML, clTRID string) string {
	return objCmd("domain", "create", "<domain:name>"+name+"</domain:name>"+nsXML+"<domain:registrant>"+testRegistrant+"</domain:registrant>", clTRID)
}

func TestHostAttrWireOn(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.HostAttr = true
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	ensureRegistrant(t, c)

	got := roundTrip(t, c, attrCreate("attr.example", hostAttrNS, "A-1"))
	require.Contains(t, got, `code="1000"`)

	got = roundTrip(t, c, objCmd("domain", "info", "<domain:name>attr.example</domain:name>", "A-2"))
	require.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:ns><domain:hostAttr><domain:hostName>ns1.attr.example</domain:hostName>`+
		`<domain:hostAddr ip="v4">192.0.2.1</domain:hostAddr><domain:hostAddr ip="v6">2001:db8::1</domain:hostAddr></domain:hostAttr>`+
		`<domain:hostAttr><domain:hostName>ns2.other.net</domain:hostName></domain:hostAttr></domain:ns>`)
	assert.NotContains(t, got, `<domain:status s="inactive"/>`)

	for _, h := range []string{"none", "sub"} {
		got = roundTrip(t, c, objCmd("domain", "info", `<domain:name hosts="`+h+`">attr.example</domain:name>`, "A-3"))
		assert.NotContains(t, got, "<domain:ns>", h)
	}

	// glue without address
	got = roundTrip(t, c, attrCreate("glue.example", `<domain:ns><domain:hostAttr><domain:hostName>ns1.glue.example</domain:hostName></domain:hostAttr><domain:hostAttr><domain:hostName>ns2.other.net</domain:hostName></domain:hostAttr></domain:ns>`, "A-4"))
	assert.Contains(t, got, `code="2306"`)
}

func TestHostAttrWireUpdate(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.HostAttr = true
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, attrCreate("attr.example", hostAttrNS, "U-1")), `code="1000"`)

	got := roundTrip(t, c, domUpdate("attr.example", `<domain:add><domain:ns><domain:hostAttr><domain:hostName>ns3.other.net</domain:hostName></domain:hostAttr></domain:ns></domain:add>`, "U-2"))
	assert.Contains(t, got, `code="1000"`)
	got = roundTrip(t, c, domUpdate("attr.example", `<domain:rem><domain:ns><domain:hostAttr><domain:hostName>ns3.other.net</domain:hostName><domain:hostAddr ip="v4">192.0.2.9</domain:hostAddr></domain:hostAttr></domain:ns></domain:rem>`, "U-3"))
	assert.Contains(t, got, `code="1000"`)
	got = roundTrip(t, c, domUpdate("attr.example", `<domain:rem><domain:ns><domain:hostAttr><domain:hostName>ns3.other.net</domain:hostName></domain:hostAttr></domain:ns></domain:rem>`, "U-4"))
	assert.Contains(t, got, `code="2303"`)

	require.Contains(t, roundTrip(t, c, hostCreate("ns1.ext.net", "U-5")), `code="1000"`)
	got = roundTrip(t, c, domUpdate("attr.example", `<domain:add><domain:ns><domain:hostObj>ns1.ext.net</domain:hostObj></domain:ns></domain:add>`, "U-6"))
	assert.Contains(t, got, `code="2306"`)
}

func TestHostAttrWireOff(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)
	got := roundTrip(t, c, attrCreate("attr.example", hostAttrNS, "O-1"))
	assert.Contains(t, got, `code="2102"`)
	assert.Contains(t, got, "hostAttr is not supported; create the host and use hostObj")
	require.Contains(t, roundTrip(t, c, attrCreate("plain.example", "", "O-2")), `code="1000"`)
	got = roundTrip(t, c, domUpdate("plain.example", `<domain:add><domain:ns><domain:hostAttr><domain:hostName>ns1.ext.net</domain:hostName></domain:hostAttr></domain:ns></domain:add>`, "O-3"))
	assert.Contains(t, got, `code="2102"`)
}
