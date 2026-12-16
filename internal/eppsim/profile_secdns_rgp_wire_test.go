//go:build unit

package eppsim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secRGPProfiles are the registry profiles exercised with secDNS and RGP combined.
var secRGPProfiles = []string{"nicat", "internetx"}

func TestProfileSecDNSWire(t *testing.T) {
	for _, name := range secRGPProfiles {
		t.Run(name, func(t *testing.T) {
			cfg := secDNSCfg(t)
			cfg.RegistryProfile = name
			s, _, c := domainEnv(t, cfg)

			body := `<domain:name>sec1.com</domain:name><domain:registrant>regc1</domain:registrant><domain:authInfo><domain:pw>p</domain:pw></domain:authInfo>`
			ext := secDNSXML("create", "", dsXML("12345", "3", "1", sha1Hex)+dsXML("54321", "8", "2", sha256Hex))
			require.Contains(t, roundTrip(t, c, objCmdExt("domain", "create", body, ext, "C-1")), `code="1000"`)

			got := roundTrip(t, c, domInfo("sec1.com", "", "", "I-1"))
			assert.Contains(t, got, `</resData><extension><secDNS:infData xmlns:secDNS="`+secDNSNS+`">`)
			assert.Equal(t, 2, strings.Count(got, "<secDNS:dsData>"))
			assert.Contains(t, got, `<secDNS:keyTag>12345</secDNS:keyTag>`)
			assert.Contains(t, got, `<secDNS:keyTag>54321</secDNS:keyTag>`)

			// update add/rem on the pre-created example.com, then read back.
			ds1, ds2, ds3 := dsXML("1", "3", "1", sha1Hex), dsXML("2", "3", "1", sha1Hex), dsXML("3", "8", "2", sha256Hex)
			require.Contains(t, roundTrip(t, c, secUpd(`<secDNS:add>`+ds1+ds2+`</secDNS:add>`, "")), `code="1000"`)
			require.Contains(t, roundTrip(t, c, secUpd(`<secDNS:rem>`+ds1+`</secDNS:rem><secDNS:add>`+ds3+`</secDNS:add>`, "")), `code="1000"`)
			info := roundTrip(t, c, domInfo("example.com", "", "", "I-2"))
			assert.Equal(t, 2, strings.Count(info, "<secDNS:dsData>"))
			assert.NotContains(t, info, `<secDNS:keyTag>1</secDNS:keyTag>`)
			assert.Contains(t, info, `<secDNS:keyTag>2</secDNS:keyTag>`)
			assert.Contains(t, info, `<secDNS:keyTag>3</secDNS:keyTag>`)

			require.NoError(t, s.global.CheckInvariants())
		})
	}
}

func TestProfileRGPWire(t *testing.T) {
	for _, name := range secRGPProfiles {
		t.Run(name, func(t *testing.T) {
			s, c := rgpEnv(t, func(cfg *Config) {
				cfg.RegistryProfile = name
				cfg.Limits.MaxDSRecords = 3
			})
			ext := secDNSXML("update", "", `<secDNS:add>`+dsXML("1", "3", "1", sha1Hex)+dsXML("2", "8", "2", sha256Hex)+`</secDNS:add>`)
			require.Contains(t, roundTrip(t, c, objCmdExt("domain", "update", "<domain:name>example.com</domain:name>", ext, "SD")), `code="1000"`)

			deleteIt(t, c)
			got := roundTrip(t, c, domInfo("example.com", "", "", "I1"))
			assert.Contains(t, got, `<domain:status s="pendingDelete"/>`)
			assert.Contains(t, got, `<rgp:rgpStatus s="redemptionPeriod"/>`)
			assert.Equal(t, 2, strings.Count(got, "<secDNS:dsData>"))
			a, b := strings.Index(got, "<secDNS:infData"), strings.Index(got, "<rgp:infData")
			assert.True(t, a >= 0 && b > a, got)

			got = roundTrip(t, c, reqRestore("example.com", "R1"))
			assert.Contains(t, got, `code="1000"`)
			assert.Contains(t, got, `<rgp:rgpStatus s="pendingRestore"/>`)
			assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I2")), `<rgp:rgpStatus s="pendingRestore"/>`)

			got = roundTrip(t, c, repRestore("example.com", strings.Replace(fullReport(), "2026-01-15T10:00:00Z", "2020-01-01T00:00:00Z", 1), "R3"))
			assert.Contains(t, got, `code="1000"`)
			got = roundTrip(t, c, domInfo("example.com", "", "", "I3"))
			assert.NotContains(t, got, "pendingDelete")
			assert.NotContains(t, got, "rgp:infData")
			assert.Equal(t, 2, strings.Count(got, "<secDNS:dsData>"))

			require.NoError(t, s.global.CheckInvariants())
		})
	}
}
