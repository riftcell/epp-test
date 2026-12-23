//go:build unit

package eppsim

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

const reqCanary = "Canary-Pw-9x"

func validLogin(clTRID string) string {
	return loginAs("regone", "secret-pw-123", clTRID)
}

func emptyHostCreate(clTRID string) string {
	return objCmd("host", "create", `<host:name></host:name>`, clTRID)
}

func reqServer(t *testing.T, mode ValidateMode, h *hookRec) (*Server, string) {
	t.Helper()
	cfg := fixedCfg(t)
	cfg.ValidateRequests = mode
	cfg.Logf = h.logf
	s := New(cfg)
	return s, startServer(t, s)
}

func stateJSON(t *testing.T, s *Server) string {
	t.Helper()
	st, err := s.State("regone")
	require.NoError(t, err)
	b, err := json.Marshal(st)
	require.NoError(t, err)
	return string(b)
}

func TestParseValidateMode(t *testing.T) {
	for in, want := range map[string]ValidateMode{"": ValidateOff, "off": ValidateOff, "warn": ValidateWarn, "reject": ValidateReject} {
		got, err := ParseValidateMode(in)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := ParseValidateMode("strict")
	require.EqualError(t, err, `unknown mode "strict" (want off, warn or reject)`)
}

func TestValidateRequestRejectKeepsSession(t *testing.T) {
	h := &hookRec{}
	s, addr := reqServer(t, ValidateReject, h)
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, validLogin("LOGIN-001")), `code="1000"`)
	before := stateJSON(t, s)

	got := roundTrip(t, c, emptyHostCreate("BAD-0001"))
	assert.Contains(t, got, `code="2001"`)
	assert.Contains(t, got, `Command syntax error`)
	assert.Contains(t, got, `<extValue>`)
	assert.Contains(t, got, `name`)
	assert.Contains(t, got, `BAD-0001`)
	assert.Equal(t, before, stateJSON(t, s))
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "CHK-0001")), `code="1000"`)
	assert.Contains(t, renderMetrics(s), `epp_mock_xsd_failures_total{direction="request",outcome="reject"} 1`)
	assert.True(t, h.logged("xsd: request failed schema"))
}

func TestValidateRequestWarnBytesEqualOff(t *testing.T) {
	h := &hookRec{}
	sw, aw := reqServer(t, ValidateWarn, h)
	_, ao := reqServer(t, ValidateOff, &hookRec{})
	cw, co := dialServer(t, aw), dialServer(t, ao)
	for _, f := range []string{validLogin("LOGIN-001"), emptyHostCreate("BAD-0001"), domCheck("example.com", "CHK-0001")} {
		assert.Equal(t, roundTrip(t, co, f), roundTrip(t, cw, f))
	}
	assert.Contains(t, renderMetrics(sw), `epp_mock_xsd_failures_total{direction="request",outcome="warn"} 1`)
	n := 0
	for _, l := range h.logs {
		if strings.Contains(l, "xsd: request failed schema") {
			n++
		}
	}
	assert.Equal(t, 1, n)
}

func TestValidateRequestPreLoginGeneric(t *testing.T) {
	s, addr := reqServer(t, ValidateReject, &hookRec{})
	c := dialServer(t, addr)
	got := roundTrip(t, c, emptyHostCreate("BAD-0001"))
	assert.Contains(t, got, `code="2001"`)
	assert.NotContains(t, got, `extValue`)
	assert.Contains(t, renderMetrics(s), `outcome="reject"} 1`)
	// the session is still open
	assert.Contains(t, roundTrip(t, c, validLogin("LOGIN-001")), `code="1000"`)
}

func TestValidateRequestReplayExcluded(t *testing.T) {
	cfg := replayCfg(replayRec(replayDomEx("a", "1000", replayDomInfoData("a.example"))))
	cfg.ValidateRequests = ValidateReject
	s := New(cfg)
	assert.False(t, s.requestsChecked())
}

func TestValidateRequestDoesNotTouchFaultCounters(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.ValidateRequests = ValidateReject
	cfg.Logf = (&hookRec{}).logf
	s, addr := metricsServer(t, cfg, fault.FaultProfile{DisconnectAfter: 2})
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, validLogin("LOGIN-001")), `code="1000"`)
	for i := 0; i < 4; i++ {
		assert.Contains(t, roundTrip(t, c, emptyHostCreate("BAD-0001")), `code="2001"`)
	}
	// the rejected frames did not count toward disconnect_after
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "CHK-0001")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "CHK-0002")), `code="1000"`)
	assert.NotContains(t, renderMetrics(s), `epp_mock_faults_total{kind="disconnect`)
}

func TestValidateRequestUnknownNamespacePasses(t *testing.T) {
	for _, mode := range []ValidateMode{ValidateWarn, ValidateReject} {
		s, addr := reqServer(t, mode, &hookRec{})
		c := dialServer(t, addr)
		require.Contains(t, roundTrip(t, c, validLogin("LOGIN-001")), `code="1000"`)
		req := eppCmd(`<check><domain:check xmlns:domain="`+domNS+`"><domain:name>example.com</domain:name></domain:check></check><extension><x:foo xmlns:x="urn:example:unknown-1.0"><x:bar>1</x:bar></x:foo></extension>`, "EXT-0001")
		got := roundTrip(t, c, req)
		assert.NotContains(t, got, `code="2001"`, string(mode))
		assert.NotContains(t, renderMetrics(s), `outcome="warn"} 1`)
		assert.NotContains(t, renderMetrics(s), `outcome="reject"} 1`)
	}
}

func TestValidateRequestSecretsNotLeaked(t *testing.T) {
	h := &hookRec{}
	s, addr := reqServer(t, ValidateReject, h)
	c := dialServer(t, addr)
	var all []string
	// login with a pw that violates the length facet, and a domain:create whose authInfo breaks a facet
	all = append(all, roundTrip(t, c, loginAs("regone", reqCanary+"-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", "LOGIN-001")))
	all = append(all, roundTrip(t, c, loginAs("regone", "secret-pw-123", "LOGIN-002")))
	all = append(all, roundTrip(t, c, objCmd("domain", "create", "<domain:name>example.com</domain:name><domain:registrant>regc1</domain:registrant><domain:authInfo><domain:pw>"+reqCanary+"</domain:pw><domain:bogus/></domain:authInfo>", "CRT-0001")))
	all = append(all, h.logs...)
	all = append(all, renderMetrics(s))
	assert.NotContains(t, strings.Join(all, "\n"), reqCanary)
}
