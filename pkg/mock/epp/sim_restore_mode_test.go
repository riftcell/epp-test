//go:build unit

package epp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/mock/epp"
)

func restoreCmd(name, op, report string) string {
	return eppOpen + `<update><domain:update xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` + name +
		`</domain:name><domain:chg/></domain:update></update><extension><rgp:update xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0">` +
		`<rgp:restore op="` + op + `">` + report + `</rgp:restore></rgp:update></extension>` + eppClose("r1")
}

const restoreReport = `<rgp:report><rgp:preData>pre</rgp:preData><rgp:postData>post</rgp:postData>` +
	`<rgp:delTime>2026-01-15T10:00:00Z</rgp:delTime><rgp:resTime>2026-01-16T10:00:00Z</rgp:resTime>` +
	`<rgp:resReason>oops</rgp:resReason><rgp:statement>s1</rgp:statement><rgp:statement>s2</rgp:statement></rgp:report>`

func TestSimRestoreModeRequestRestoresAtOnce(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)), epp.WithRGP(true), epp.WithRestoreMode("request"))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Contains(t, c.mustSend(domainDelete("a.example")), `code="1001"`)
	assert.Contains(t, c.domainInfo("a.example"), "redemptionPeriod")

	got := c.mustSend(restoreCmd("a.example", "request", ""))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, "rgp:upData")
	info := c.domainInfo("a.example")
	assert.NotContains(t, info, "rgpStatus")
	assert.NotContains(t, info, "pendingDelete")
	assert.Contains(t, c.mustSend(restoreCmd("a.example", "report", restoreReport)), `code="2304"`)
}

func TestSimRestoreModeReportDefault(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)), epp.WithRGP(true))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Contains(t, c.mustSend(domainDelete("a.example")), `code="1001"`)
	got := c.mustSend(restoreCmd("a.example", "request", ""))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `pendingRestore`)
	assert.Contains(t, c.mustSend(restoreCmd("a.example", "report", restoreReport)), `code="1000"`)
}

func TestSimHostAttrAndRestoreModeOptions(t *testing.T) {
	assert.True(t, newSim(t, epp.WithRestoreMode("bogus")))
	assert.False(t, newSim(t, epp.WithRestoreMode("request"), epp.WithHostAttr()))
}
