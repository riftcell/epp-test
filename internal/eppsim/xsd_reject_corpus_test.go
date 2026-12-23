//go:build unit

package eppsim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type rejectCase struct {
	name  string
	frame string
}

// rejectCases are request frames a strict registry refuses; each is sent after login on a server that already
// holds example.com.
func rejectCases() []rejectCase {
	return []rejectCase{
		{"empty_host_name", emptyHostCreate("REJ-0001")},
		{"empty_ns_removal", domUpdate("example.com", `<domain:rem><domain:ns></domain:ns></domain:rem>`, "REJ-0002")},
		{"escaped_raw_parse_level", objCmd("contact", "check", `<contact:id>a&b</contact:id>`, "REJ-0003")},
		{"escaped_raw_lt_parse_level", objCmd("domain", "check", `<domain:name>a<b.example</domain:name>`, "REJ-0004")},
		{"escaped_facet_after_unescape", objCmd("contact", "check", `<contact:id>aaaaaaaa&amp;bbbbbbbb</contact:id>`, "REJ-0005")},
		{"escaped_domain_facet_after_unescape", objCmd("domain", "check", `<domain:name>`+strings.Repeat("a&amp;", 130)+`</domain:name>`, "REJ-0006")},
		{"out_of_order", objCmd("domain", "create", `<domain:registrant>`+testRegistrant+`</domain:registrant><domain:name>other.com</domain:name>`, "REJ-0007")},
	}
}

func rejectServer(t *testing.T, mode ValidateMode) (*Server, string) {
	t.Helper()
	cfg := fixedCfg(t)
	cfg.ValidateRequests = mode
	cfg.Logf = (&hookRec{}).logf
	s := New(cfg)
	return s, startServer(t, s)
}

func TestRejectCorpus(t *testing.T) {
	setup := func(t *testing.T, mode ValidateMode) (*Server, string, func() string) {
		s, addr := rejectServer(t, mode)
		c := dialServer(t, addr)
		require.Contains(t, roundTrip(t, c, validLogin("LOGIN-001")), `code="1000"`)
		ensureRegistrant(t, c)
		require.Contains(t, roundTrip(t, c, domCreatePW("example.com", "Secret-2fooBar", "SETUP-01")), `code="1000"`)
		return s, addr, func() string { return stateJSON(t, s) }
	}

	for _, tc := range rejectCases() {
		t.Run(tc.name, func(t *testing.T) {
			s, addr, snap := setup(t, ValidateReject)
			c := dialServer(t, addr)
			require.Contains(t, roundTrip(t, c, validLogin("LOGIN-002")), `code="1000"`)
			before := snap()
			got := roundTrip(t, c, tc.frame)
			assert.Contains(t, got, `code="2001"`)
			assert.Contains(t, got, `Command syntax error`)
			assert.Equal(t, before, snap(), "registry snapshot must not change")
			assert.Contains(t, roundTrip(t, c, domCheck("example.com", "AFTER-01")), `code="1000"`, "session stays open")
			assert.Contains(t, renderMetrics(s), `epp_mock_xsd_failures_total{direction="request",outcome="reject"} 1`)
		})
	}

	t.Run("pre_login_generic", func(t *testing.T) {
		_, addr := rejectServer(t, ValidateReject)
		c := dialServer(t, addr)
		got := roundTrip(t, c, emptyHostCreate("REJ-0009"))
		assert.Contains(t, got, `code="2001"`)
		assert.NotContains(t, got, `extValue`)
		assert.Contains(t, roundTrip(t, c, validLogin("LOGIN-003")), `code="1000"`)
	})

	t.Run("warn_mode_unchanged", func(t *testing.T) {
		sw, aw, _ := setup(t, ValidateWarn)
		_, ao, _ := setup(t, ValidateOff)
		cw, co := dialServer(t, aw), dialServer(t, ao)
		require.Contains(t, roundTrip(t, cw, validLogin("LOGIN-002")), `code="1000"`)
		require.Contains(t, roundTrip(t, co, validLogin("LOGIN-002")), `code="1000"`)
		for _, tc := range rejectCases() {
			assert.Equal(t, roundTrip(t, co, tc.frame), roundTrip(t, cw, tc.frame), tc.name)
		}
		assert.Contains(t, renderMetrics(sw), `epp_mock_xsd_failures_total{direction="request",outcome="warn"} `)
		assert.NotContains(t, renderMetrics(sw), `direction="request",outcome="warn"} 0`)
		assert.NotContains(t, renderMetrics(sw), `outcome="reject"} 1`)
	})
}
