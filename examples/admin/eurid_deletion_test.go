//go:build unit

package admin_test

import (
	"crypto/tls"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the EURid deletion and quarantine doc sections. Each test runs against
// the in-process eurid profile on the virtual clock, so no network and no waiting is involved.

const euridSeed = baseSeed + `
domains:
  - name: example.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ex
  - name: other.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ot
`

const quarantineWindow = 40 * 24 * time.Hour

// euridSim starts an eurid simulator with two seeded domains owned by reg-a and logs reg-a and reg-b in
// with the alias domain-ext URI (the http://www.eurid.eu/xml/epp/ form).
func euridSim(t *testing.T, opts ...eppmock.SimOption) (sim *eppmock.SimServer, a, b *tls.Conn) {
	t.Helper()
	opts = append([]eppmock.SimOption{eppmock.WithProfile("eurid"), eppmock.WithSeedYAML([]byte(euridSeed))}, opts...)
	sim = startSim(t, opts...)
	a, b = dialSim(t, sim), dialSim(t, sim)
	require.Contains(t, send(t, a, loginExtXML("reg-a", "pw", euridDomExtAlias)), `code="1000"`)
	require.Contains(t, send(t, b, loginExtXML("reg-b", "pw", euridDomExtAlias)), `code="1000"`)
	return sim, a, b
}

// The XML blocks of docs/how-to-eurid-deletion.md. The tests below assert them against what is sent or received.
const euridAliasExtSample = `<svcExtension>
  <extURI>http://www.eurid.eu/xml/epp/domain-ext-2.4</extURI>
</svcExtension>`

const euridScheduleDeleteSample = `<delete><domain:delete xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:delete></delete>
<extension><domain-ext:delete xmlns:domain-ext="urn:ietf:params:xml:ns:domain-ext-2.4">
  <domain-ext:schedule><domain-ext:delDate>2026-02-01</domain-ext:delDate></domain-ext:schedule>
</domain-ext:delete></extension>`

const euridQuarantineInfoSample = `<domain-ext:infData xmlns:domain-ext="urn:ietf:params:xml:ns:domain-ext-2.4">
  <domain-ext:quarantined>true</domain-ext:quarantined>
  <domain-ext:availableDate>2026-03-13T00:00:00.000Z</domain-ext:availableDate>
  <domain-ext:deletionDate>2026-02-01T00:00:00.000Z</domain-ext:deletionDate>
</domain-ext:infData>`

var (
	euridIndentRe  = regexp.MustCompile(`\n\s*`)
	euridInfDataRe = regexp.MustCompile(`(?s)<domain-ext:infData.*?</domain-ext:infData>`)
	euridDateRe    = regexp.MustCompile(`>\d{4}-\d{2}-\d{2}T[^<]*<`)
	euridNSRe      = regexp.MustCompile(`xmlns:domain-ext="[^"]*"`)
)

// compactXML drops the line breaks and indentation of a doc block.
func compactXML(s string) string { return euridIndentRe.ReplaceAllString(strings.TrimSpace(s), "") }

// normInfData blanks the timestamps and the extension namespace form, which depend on the clock and the login.
func normInfData(s string) string {
	s = euridDateRe.ReplaceAllString(compactXML(s), ">DATE<")
	return euridNSRe.ReplaceAllString(s, `xmlns:domain-ext="NS"`)
}

func dateAfter(sim *eppmock.SimServer, d time.Duration) string {
	return sim.Now().Add(d).Format("2006-01-02")
}

func TestEuridDeletion_ScheduleThenCancel(t *testing.T) {
	sim, a, _ := euridSim(t, eppmock.WithStrictServices())
	assert.Contains(t, compactXML(loginExtXML("reg-a", "pw", euridDomExtAlias)), compactXML(euridAliasExtSample))
	assert.Contains(t, compactXML(euridScheduleXML("example.com", "urn:ietf:params:xml:ns:domain-ext-2.4", "2026-02-01")), compactXML(euridScheduleDeleteSample))
	got := send(t, a, euridScheduleXML("example.com", euridDomExtAlias, dateAfter(sim, 10*24*time.Hour)))
	require.Contains(t, got, `code="1000"`)

	info := send(t, a, infoDomainXML("example.com"))
	assert.Contains(t, info, "deletionDate")
	assert.NotContains(t, info, "pendingDelete")
	assert.NotContains(t, info, "serverHold")

	require.Contains(t, send(t, a, euridCancelXML("example.com", euridDomExtAlias)), `code="1000"`)
	assert.NotContains(t, send(t, a, infoDomainXML("example.com")), "deletionDate")
}

func TestEuridDeletion_ScheduleAdvanceQuarantine(t *testing.T) {
	sim, a, b := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	require.Contains(t, send(t, a, euridScheduleXML("example.com", euridDomExtAlias, dateAfter(sim, 10*24*time.Hour))), `code="1000"`)
	_, err := sim.Advance(11 * 24 * time.Hour)
	require.NoError(t, err)

	info := send(t, a, infoDomainXML("example.com"))
	for _, want := range []string{`s="serverHold"`, `s="pendingDelete"`, "quarantined", "availableDate", "deletionDate"} {
		assert.Contains(t, info, want)
	}
	require.Regexp(t, euridInfDataRe, info)
	assert.Equal(t, normInfData(euridQuarantineInfoSample), normInfData(euridInfDataRe.FindString(info)))
	assert.Contains(t, send(t, a, checkXML("example.com")), `avail="0"`)
	// other registrars cannot see a quarantined name
	assert.Contains(t, send(t, b, infoDomainXML("example.com")), `code="2303"`)
}

func TestEuridDeletion_PlainDeleteQuarantines(t *testing.T) {
	_, a, _ := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	require.Contains(t, send(t, a, deleteDomainXML("example.com")), `code="1000"`)
	info := send(t, a, infoDomainXML("example.com"))
	assert.Contains(t, info, `s="pendingDelete"`)
	assert.Contains(t, info, "quarantined")
	// a second delete of a quarantined name is refused
	assert.Contains(t, send(t, a, deleteDomainXML("example.com")), `code="2304"`)
}

func TestEuridDeletion_RestoreByRenew(t *testing.T) {
	_, a, _ := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	exp := exDateFrom(t, send(t, a, infoDomainXML("example.com")))
	require.Contains(t, send(t, a, deleteDomainXML("example.com")), `code="1000"`)

	got := send(t, a, renewXML("example.com", exp))
	require.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, "domain:renData")
	assert.NotEqual(t, exp, exDateFrom(t, got))

	info := send(t, a, infoDomainXML("example.com"))
	assert.NotContains(t, info, "pendingDelete")
	assert.NotContains(t, info, "quarantined")
	assert.NotContains(t, info, "serverHold")
}

func TestEuridDeletion_AdvanceToPurged(t *testing.T) {
	sim, a, b := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	require.Contains(t, send(t, a, deleteDomainXML("other.com")), `code="1000"`)
	_, err := sim.Advance(41 * 24 * time.Hour)
	require.NoError(t, err)

	assert.Contains(t, send(t, a, infoDomainXML("other.com")), `code="2303"`)
	assert.Contains(t, send(t, a, checkXML("other.com")), `avail="1"`)

	poll := send(t, a, pollReqXML())
	require.Contains(t, poll, `code="1301"`)
	assert.Contains(t, poll, "other.com was deleted at the end of its quarantine period.")
	require.Contains(t, send(t, a, pollAckXML(msgID(t, poll))), `code="1000"`)
	assert.Contains(t, send(t, a, pollReqXML()), `code="1300"`)
	assert.Contains(t, send(t, b, pollReqXML()), `code="1300"`)
}

func TestEuridDeletion_CancelNothingScheduled(t *testing.T) {
	_, a, _ := euridSim(t)
	assert.Contains(t, send(t, a, euridCancelXML("example.com", euridDomExtAlias)), `code="2304"`)
}

func TestEuridDeletion_CancelInQuarantine(t *testing.T) {
	_, a, _ := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	require.Contains(t, send(t, a, deleteDomainXML("example.com")), `code="1000"`)
	assert.Contains(t, send(t, a, euridCancelXML("example.com", euridDomExtAlias)), `code="2304"`)
}

func TestEuridDeletion_CancelOtherRegistrar(t *testing.T) {
	sim, a, b := euridSim(t)
	require.Contains(t, send(t, a, euridScheduleXML("example.com", euridDomExtAlias, dateAfter(sim, 10*24*time.Hour))), `code="1000"`)
	assert.Contains(t, send(t, b, euridCancelXML("example.com", euridDomExtAlias)), `code="2201"`)
}

func TestEuridDeletion_RenewOtherRegistrar(t *testing.T) {
	_, a, b := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	exp := exDateFrom(t, send(t, a, infoDomainXML("example.com")))
	require.Contains(t, send(t, a, deleteDomainXML("example.com")), `code="1000"`)
	assert.Contains(t, send(t, b, renewXML("example.com", exp)), `code="2201"`)
}

func TestEuridDeletion_RenewPurgedOrUnknown(t *testing.T) {
	sim, a, _ := euridSim(t, eppmock.WithQuarantine(quarantineWindow))
	exp := exDateFrom(t, send(t, a, infoDomainXML("other.com")))
	require.Contains(t, send(t, a, deleteDomainXML("other.com")), `code="1000"`)
	_, err := sim.Advance(41 * 24 * time.Hour)
	require.NoError(t, err)
	assert.Contains(t, send(t, a, renewXML("other.com", exp)), `code="2303"`)
	assert.Contains(t, send(t, a, renewXML("never-existed.com", exp)), `code="2303"`)
}

func TestEuridDeletion_ScheduleBadDates(t *testing.T) {
	sim, a, _ := euridSim(t)
	empty := euridDeleteXML("example.com", euridDomExtAlias, `<domain-ext:schedule/>`)
	assert.Contains(t, send(t, a, empty), `code="2003"`)
	assert.Contains(t, send(t, a, euridScheduleXML("example.com", euridDomExtAlias, "garbage")), `code="2005"`)
	assert.Contains(t, send(t, a, euridScheduleXML("example.com", euridDomExtAlias, dateAfter(sim, -24*time.Hour))), `code="2004"`)
	// after the domain's exDate
	assert.Contains(t, send(t, a, euridScheduleXML("example.com", euridDomExtAlias, dateAfter(sim, 5*365*24*time.Hour))), `code="2004"`)
}

func TestEuridDeletion_ScheduleAndCancel(t *testing.T) {
	sim, a, _ := euridSim(t)
	both := euridDeleteXML("example.com", euridDomExtAlias,
		`<domain-ext:schedule><domain-ext:delDate>`+dateAfter(sim, 24*time.Hour)+`</domain-ext:delDate></domain-ext:schedule><domain-ext:cancel/>`)
	assert.Contains(t, send(t, a, both), `code="2001"`)
}
