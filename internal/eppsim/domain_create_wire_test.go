//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDomainCreateRules(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, validContact("adm1", "P-1")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, hostCreate("ns1.ext.net", "P-2")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, hostCreate("ns2.ext.net", "P-3")), `code="1000"`)

	got := roundTrip(t, c, objCmd("domain", "create", "<domain:name>a.example</domain:name>", "R-1"))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, `<epp:undef>domain:registrant</epp:undef>`)

	got = roundTrip(t, c, objCmd("domain", "create", "<domain:name>a.example</domain:name><domain:registrant>ghost</domain:registrant>", "R-2"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>ghost</epp:undef>`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>a.example</domain:name><domain:registrant>regc1</domain:registrant><domain:contact type="admin">ghost2</domain:contact>`, "R-3"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>ghost2</epp:undef>`)

	assert.Contains(t, roundTrip(t, c, domCreateNS("b.example", "R-4", "ns1.ext.net")), `code="2306"`)
	got = roundTrip(t, c, domCreateNS("b.example", "R-5", "ns1.ext.net", "nsx.ext.net"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>nsx.ext.net</epp:undef>`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>h.example</domain:name><domain:ns><domain:hostAttr><domain:hostName>ns9.ext.net</domain:hostName></domain:hostAttr></domain:ns><domain:registrant>regc1</domain:registrant>`, "R-6"))
	assert.Contains(t, got, `code="2102"`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>ok.example</domain:name><domain:ns><domain:hostObj>ns1.ext.net</domain:hostObj><domain:hostObj>ns2.ext.net</domain:hostObj></domain:ns><domain:registrant>regc1</domain:registrant><domain:contact type="admin">adm1</domain:contact>`, "R-7"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:name>ok.example</domain:name><domain:crDate>2026-01-15T10:00:00Z</domain:crDate><domain:exDate>2027-01-15T10:00:00Z</domain:exDate>`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>p1.example</domain:name><domain:period unit="m">11</domain:period><domain:registrant>regc1</domain:registrant>`, "R-8"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `<epp:undef>domain:period</epp:undef>`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>p2.example</domain:name><domain:period unit="y">10</domain:period><domain:registrant>regc1</domain:registrant>`, "R-9"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:exDate>2036-01-15T10:00:00Z</domain:exDate>`)
}
