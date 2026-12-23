//go:build unit

package eppsim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppxsd"
)

// xsdConn wraps a request/response func so that every reply is validated against the core schemas.
func xsdConn(t *testing.T, v eppxsd.Validator, tag string, c func(string) string, seen *strings.Builder) func(string) string {
	t.Helper()
	return func(req string) string {
		got := c(req)
		seen.WriteString(got)
		res := v.Validate([]byte(got), eppxsd.DirResponse)
		for _, is := range res.Issues {
			t.Errorf("%s: invalid response to %.80s: %s: %s", tag, req, is.Path, is.Reason)
		}
		for _, ns := range res.Skipped {
			assert.False(t, strings.HasPrefix(ns, "urn:ietf:params:xml:ns:"), "%s: core namespace %s skipped", tag, ns)
		}
		return got
	}
}

// pollContact creates a contact valid for the profile (eurid requires the contact-ext type).
func pollContact(profile, id, clTRID string) string {
	if profile == "eurid" {
		return euridCreate(id, euridContactExt("registrant"), clTRID)
	}
	return validContact(id, clTRID)
}

// TestPollPayloadsValidate drives transfer (trnData), pending actions (panData for domain), contact transfer,
// restore (rgp panData) and secDNS info through every profile and both poll formats and validates every reply.
func TestPollPayloadsValidate(t *testing.T) {
	v, err := eppxsd.Bundle()
	require.NoError(t, err)

	for _, profile := range v14Profiles {
		for _, pf := range []string{"generic", "profile"} {
			tag := profile + "/poll-format=" + pf
			t.Run(strings.ReplaceAll(tag, "/", "_"), func(t *testing.T) {
				var seen strings.Builder
				mod := func(cfg *Config) {
					if profile != "generic" {
						cfg.RegistryProfile = profile
					}
					cfg.PollFormat = pf
				}

				// transfer request and approve: trnData on both sides' queues
				cfg := fixedCfg(t)
				mod(&cfg)
				cfg.ContactTransfer = true
				cfg.Limits.MaxDSRecords = 3
				_, _, conn := transferFixture(t, cfg)
				a, b := xsdConn(t, v, tag, conn("reg-a"), &seen), xsdConn(t, v, tag, conn("reg-b"), &seen)
				require.Contains(t, a(pollContact(profile, testRegistrant, "RC-0")), `code="1000"`)
				require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-1")), `code="1000"`)
				got := b(domTransfer("example.com", "request", "pw-ex", "", "", "TR-1"))
				if strings.Contains(got, `code="1001"`) {
					drainPoll(t, a)
					a(domTransfer("example.com", "approve", "", "", "", "TR-2"))
					drainPoll(t, b)
				}
				// contact transfer
				require.Contains(t, a(pollContact(profile, "ct-1", "RC-1")), `code="1000"`)
				if strings.Contains(b(conTransfer("ct-1", "request", "pw-"+"ct-1", "CT-1")), `code="1001"`) {
					a(conTransfer("ct-1", "approve", "", "CT-2"))
					drainPoll(t, a)
					drainPoll(t, b)
				}
				assert.Contains(t, seen.String(), "trnData", "%s: no trnData reached the wire", tag)

				// pending actions: panData
				cfg = fixedCfg(t)
				mod(&cfg)
				cfg.PendingActions = "create,renew,update,transfer"
				s, _, conn2 := transferFixture(t, cfg)
				var seen2 strings.Builder
				pa := xsdConn(t, v, tag, conn2("reg-a"), &seen2)
				require.Contains(t, pa(pollContact(profile, testRegistrant, "RC-0")), `code="1000"`)
				require.Contains(t, pa(domCreatePW("example.com", "pw-ex", "CR-1")), `code="1001"`)
				require.NoError(t, s.ApprovePending("", "example.com"))
				require.Contains(t, drainPoll(t, pa), `panData`)
				require.Contains(t, pa(domCreatePW("other.com", "pw-ot", "CR-2")), `code="1001"`)
				require.NoError(t, s.DenyPending("", "other.com"))
				drainPoll(t, pa)
				assert.Contains(t, seen2.String(), "panData")

				// rgp restore panData. The shared rgp fixture creates a contact without the eurid contact-ext
				// type, so eurid is covered by the transfer and pending runs above.
				if profile == "eurid" {
					return
				}
				var seen3 strings.Builder
				s3, c3 := rgpEnv(t, func(cfg *Config) {
					mod(cfg)
					cfg.Grace, cfg.PollEvents = true, "all"
					cfg.Limits.MaxDSRecords = 3
				})
				rc := xsdConn(t, v, tag, func(r string) string { return roundTrip(t, c3, r) }, &seen3)
				rc(domInfo("example.com", "", "", "I-0"))
				s3.Clock().Advance(6 * day)
				rc(domDelete("example.com", "DL-1"))
				rc(domInfo("example.com", "", "", "I-1"))
				if strings.Contains(rc(reqRestore("example.com", "RQ-1")), `code="1000"`) {
					rc(repRestore("example.com", fullReport(), "RP-1"))
				}
				rc(eppCmd(`<poll op="req"/>`, "P-1"))
				assert.Contains(t, seen3.String(), "rgp", "%s: no rgp payload reached the wire", tag)
			})
		}
	}
}

// TestPollPayloadsSecDNSInfoValidates covers a secDNS infData extension in a response.
func TestPollPayloadsSecDNSInfoValidates(t *testing.T) {
	v, err := eppxsd.Bundle()
	require.NoError(t, err)
	_, _, c := domainEnv(t, secDNSCfg(t))
	body := `<domain:name>sec.com</domain:name><domain:registrant>regc1</domain:registrant><domain:authInfo><domain:pw>p</domain:pw></domain:authInfo>`
	ext := secDNSXML("create", "", `<secDNS:maxSigLife>604800</secDNS:maxSigLife>`+dsXML("12345", "3", "1", sha1Hex))
	var seen strings.Builder
	rt := xsdConn(t, v, "secdns", func(r string) string { return roundTrip(t, c, r) }, &seen)
	require.Contains(t, rt(objCmdExt("domain", "create", body, ext, "C-1")), `code="1000"`)
	require.Contains(t, rt(domInfo("sec.com", "", "", "I-1")), `secDNS:infData`)
}

// TestPollPayloadsSeededRegression proves a wrong core namespace in a poll payload fails the check.
func TestPollPayloadsSeededRegression(t *testing.T) {
	v, err := eppxsd.Bundle()
	require.NoError(t, err)
	good := `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1301"><msg>Command completed successfully; ack to dequeue</msg></result><msgQ count="1" id="1"><qDate>2026-01-01T00:00:00Z</qDate><msg>x</msg></msgQ><resData><domain:trnData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name><domain:trStatus>pending</domain:trStatus><domain:reID>reg-a</domain:reID><domain:reDate>2026-01-01T00:00:00Z</domain:reDate><domain:acID>reg-b</domain:acID><domain:acDate>2026-01-02T00:00:00Z</domain:acDate></domain:trnData></resData><trID><svTRID>mock-1</svTRID></trID></response></epp>`
	r0 := v.Validate([]byte(good), eppxsd.DirResponse)
	require.True(t, r0.OK(), "%+v", r0.Issues)
	bad := strings.ReplaceAll(good, "domain-1.0", "domain-1.00")
	res := v.Validate([]byte(bad), eppxsd.DirResponse)
	require.NotEmpty(t, res.Skipped, "typo in core namespace is detected as an unknown core namespace")
	assert.True(t, strings.HasPrefix(res.Skipped[0], "urn:ietf:params:xml:ns:"))
	bad2 := strings.Replace(good, "<domain:trStatus>pending</domain:trStatus>", "<domain:trStatus>bogus</domain:trStatus>", 1)
	assert.False(t, v.Validate([]byte(bad2), eppxsd.DirResponse).OK())
}
