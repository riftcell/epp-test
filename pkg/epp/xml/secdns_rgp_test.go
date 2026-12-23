//go:build unit

package xml_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	xml "github.com/riftcell/epp-test/internal/xmlns"

	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
)

const (
	secNS = `xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1"`
	rgpNS = `xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"`
)

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := xml.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func TestSecDNSCreateMarshal(t *testing.T) {
	got := marshal(t, eppxml.SecDNSCreate{MaxSigLife: 604800, DSData: []eppxml.SecDNSDSData{{12345, 13, 1, "49FD"}}})
	want := `<secDNS:create ` + secNS + `><secDNS:maxSigLife>604800</secDNS:maxSigLife><secDNS:dsData><secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>13</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>49FD</secDNS:digest></secDNS:dsData></secDNS:create>`
	assert.Equal(t, want, got)
	assert.Equal(t, 1, strings.Count(got, "xmlns:secDNS="))
}

func TestSecDNSUpdateMarshal(t *testing.T) {
	d := eppxml.SecDNSDSData{1, 8, 2, "AB"}
	dsx := `<secDNS:dsData><secDNS:keyTag>1</secDNS:keyTag><secDNS:alg>8</secDNS:alg><secDNS:digestType>2</secDNS:digestType><secDNS:digest>AB</secDNS:digest></secDNS:dsData>`
	got := marshal(t, eppxml.SecDNSUpdate{
		Urgent: "true",
		Rem:    &eppxml.SecDNSRem{DSData: []eppxml.SecDNSDSData{d}},
		Add:    &eppxml.SecDNSAdd{DSData: []eppxml.SecDNSDSData{d}},
		Chg:    &eppxml.SecDNSChg{MaxSigLife: 9},
	})
	want := `<secDNS:update ` + secNS + ` urgent="true"><secDNS:rem>` + dsx + `</secDNS:rem><secDNS:add>` + dsx + `</secDNS:add><secDNS:chg><secDNS:maxSigLife>9</secDNS:maxSigLife></secDNS:chg></secDNS:update>`
	assert.Equal(t, want, got)
	assert.Equal(t, 1, strings.Count(got, "xmlns:secDNS="))

	got = marshal(t, eppxml.SecDNSUpdate{Rem: &eppxml.SecDNSRem{All: "true"}})
	assert.Equal(t, `<secDNS:update `+secNS+`><secDNS:rem><secDNS:all>true</secDNS:all></secDNS:rem></secDNS:update>`, got)
}

func TestRGPMarshal(t *testing.T) {
	got := marshal(t, eppxml.RGPUpdate{Restore: eppxml.RGPRestore{Op: "request"}})
	assert.Equal(t, `<rgp:update `+rgpNS+`><rgp:restore op="request"></rgp:restore></rgp:update>`, got)

	got = marshal(t, eppxml.RGPUpdate{Restore: eppxml.RGPRestore{Op: "report", Report: &eppxml.RGPReport{
		PreData: "pre", PostData: "post", DelTime: "2026-01-01T00:00:00Z", ResTime: "2026-01-02T00:00:00Z", ResReason: "why",
		Statements: []eppxml.RGPStatement{{"en", "s1"}, {"en", "s2"}},
	}}})
	want := `<rgp:update ` + rgpNS + `><rgp:restore op="report"><rgp:report><rgp:preData>pre</rgp:preData><rgp:postData>post</rgp:postData><rgp:delTime>2026-01-01T00:00:00Z</rgp:delTime><rgp:resTime>2026-01-02T00:00:00Z</rgp:resTime><rgp:resReason>why</rgp:resReason><rgp:statement lang="en">s1</rgp:statement><rgp:statement lang="en">s2</rgp:statement></rgp:report></rgp:restore></rgp:update>`
	assert.Equal(t, want, got)
	assert.Equal(t, 1, strings.Count(got, "xmlns:rgp="))

	got = marshal(t, eppxml.RGPUpdate{Restore: eppxml.RGPRestore{Op: "report", Report: &eppxml.RGPReport{Other: "o"}}})
	assert.Contains(t, got, "<rgp:other>o</rgp:other>")
}

func TestDomainUpdateChg(t *testing.T) {
	base := marshal(t, eppxml.DomainUpdateCommand{Name: "a.de"})
	assert.NotContains(t, base, "domain:chg")
	got := marshal(t, eppxml.DomainUpdateCommand{Name: "a.de", Chg: &eppxml.DomainUpdateChg{}})
	assert.Contains(t, got, "<domain:chg></domain:chg>")
}

func TestInfDataUnmarshal(t *testing.T) {
	in := `<x xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1" xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><secDNS:infData><secDNS:maxSigLife>5</secDNS:maxSigLife><secDNS:dsData><secDNS:keyTag>1</secDNS:keyTag><secDNS:alg>8</secDNS:alg><secDNS:digestType>2</secDNS:digestType><secDNS:digest>AB</secDNS:digest></secDNS:dsData></secDNS:infData><rgp:infData><rgp:rgpStatus s="redemptionPeriod"/></rgp:infData><rgp:upData><rgp:rgpStatus s="pendingRestore"/></rgp:upData></x>`
	var w struct {
		Sec *eppxml.SecDNSInfData `xml:"urn:ietf:params:xml:ns:secDNS-1.1 infData"`
		Inf *eppxml.RGPInfData    `xml:"urn:ietf:params:xml:ns:rgp-1.0 infData"`
		Up  *eppxml.RGPUpData     `xml:"urn:ietf:params:xml:ns:rgp-1.0 upData"`
	}
	require.NoError(t, xml.Unmarshal([]byte(in), &w))
	require.NotNil(t, w.Sec)
	assert.Equal(t, 5, w.Sec.MaxSigLife)
	assert.Equal(t, []eppxml.SecDNSDSData{{1, 8, 2, "AB"}}, w.Sec.DSData)
	require.NotNil(t, w.Inf)
	assert.Equal(t, "redemptionPeriod", w.Inf.Statuses[0].S)
	require.NotNil(t, w.Up)
	assert.Equal(t, "pendingRestore", w.Up.Statuses[0].S)
}
