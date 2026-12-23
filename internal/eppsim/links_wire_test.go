//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinkedWire(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, hostCreate("ns1.ext.net", "L-1")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, hostCreate("ns2.ext.net", "L-2")), `code="1000"`)

	got := roundTrip(t, c, contactInfo(testRegistrant, "", "L-3"))
	assert.Contains(t, got, `<contact:status s="ok"/>`)
	assert.NotContains(t, got, `s="linked"`)
	got = roundTrip(t, c, hostInfo("ns1.ext.net", "L-4"))
	assert.Contains(t, got, `<host:status s="ok"/>`)
	assert.NotContains(t, got, `s="linked"`)

	require.Contains(t, roundTrip(t, c, domCreateNS("example.com", "D-1", "ns1.ext.net", "ns2.ext.net")), `code="1000"`)

	assert.Contains(t, roundTrip(t, c, contactInfo(testRegistrant, "", "L-5")), `<contact:status s="ok"/><contact:status s="linked"/>`)
	assert.Contains(t, roundTrip(t, c, hostInfo("ns1.ext.net", "L-6")), `<host:status s="ok"/><host:status s="linked"/>`)

	got = roundTrip(t, c, objCmd("contact", "delete", `<contact:id>`+testRegistrant+`</contact:id>`, "L-7"))
	assert.Contains(t, got, `code="2305"`)
	assert.Contains(t, got, `<epp:undef>example.com</epp:undef>`)
	got = roundTrip(t, c, objCmd("host", "delete", `<host:name>ns1.ext.net</host:name>`, "L-8"))
	assert.Contains(t, got, `code="2305"`)
	assert.Contains(t, got, `<epp:undef>example.com</epp:undef>`)

	got = roundTrip(t, c, contactUpdate(testRegistrant, `<contact:add><contact:status s="linked"/></contact:add>`, "L-9"))
	assert.Contains(t, got, `code="2306"`)

	require.Contains(t, roundTrip(t, c, contactUpdate(testRegistrant, `<contact:add><contact:status s="clientUpdateProhibited"/></contact:add>`, "L-10")), `code="1000"`)
	got = roundTrip(t, c, contactInfo(testRegistrant, "", "L-11"))
	assert.Contains(t, got, `<contact:status s="clientUpdateProhibited"/><contact:status s="linked"/>`)
	assert.NotContains(t, got, `s="ok"`)
}

func TestContactHostProhibitionsWire(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)

	chg := `<contact:chg><contact:email>new@example.com</contact:email></contact:chg>`
	require.Contains(t, roundTrip(t, c, contactUpdate(testRegistrant, `<contact:add><contact:status s="clientUpdateProhibited"/></contact:add>`, "P-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactUpdate(testRegistrant, chg, "P-2")), `code="2304"`)
	got := roundTrip(t, c, contactUpdate(testRegistrant, `<contact:rem><contact:status s="clientUpdateProhibited"/></contact:rem>`+chg, "P-3"))
	assert.Contains(t, got, `code="1000"`)

	require.Contains(t, roundTrip(t, c, hostCreate("ns1.ext.net", "P-4")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, hostUpdate("ns1.ext.net", `<host:add><host:status s="clientDeleteProhibited"/></host:add>`, "P-5")), `code="1000"`)
	got = roundTrip(t, c, objCmd("host", "delete", `<host:name>ns1.ext.net</host:name>`, "P-6"))
	assert.Contains(t, got, `code="2304"`)
}
