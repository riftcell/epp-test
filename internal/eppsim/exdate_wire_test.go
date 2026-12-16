//go:build unit

package eppsim

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var upDateRe = regexp.MustCompile(`<domain:upDate>(\d{4}-\d{2}-\d{2}T[0-9:]+Z)`)

func exDateCfg(t *testing.T, mode string) Config {
	cfg := fixedCfg(t)
	cfg.RGP, cfg.Grace = true, true
	cfg.ExDateMode = mode
	return cfg
}

func TestExDateAutoRenewWire(t *testing.T) {
	s, _, conn := transferFixture(t, exDateCfg(t, "autorenew"))
	a := conn("reg-a")
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)
	require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-1")), `code="1000"`)
	orig := exDateOf(t, a(domInfo("example.com", "", "", "I-0")))

	_, err := s.AdvanceBy("+367d")
	require.NoError(t, err)
	info := a(domInfo("example.com", "", "", "I-1"))
	renewed := exDateOf(t, info)
	assert.NotEqual(t, orig, renewed)
	assert.Equal(t, orig[:4], "2027")
	assert.Equal(t, "2028"+orig[4:], renewed)
	assert.Contains(t, info, `<rgp:rgpStatus s="autoRenewPeriod"/>`)
	m := upDateRe.FindStringSubmatch(info)
	require.NotNil(t, m, info)
	assert.Equal(t, orig, m[1][:10], "upDate is the original exDate, not the current time")

	// stale curExpDate is refused, the current one succeeds
	assert.Contains(t, a(domRenew("example.com", orig, "1", "y", "R-1")), `code="2306"`)
	assert.Contains(t, a(domRenew("example.com", renewed, "1", "y", "R-2")), `code="1000"`)
}

func TestExDateExpireWire(t *testing.T) {
	s, _, conn := transferFixture(t, exDateCfg(t, "expire"))
	a := conn("reg-a")
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)
	require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-1")), `code="1000"`)
	_, err := s.AdvanceBy("+367d")
	require.NoError(t, err)
	info := a(domInfo("example.com", "", "", "I-1"))
	assert.Contains(t, info, `<domain:status s="pendingDelete"/>`)
	assert.Contains(t, info, rgpInfoXML("redemptionPeriod"))
	require.Contains(t, a(reqRestore("example.com", "RQ-1")), `code="1000"`)
	require.Contains(t, a(repRestore("example.com", fullReport(), "RP-1")), `code="1000"`)
	assert.NotContains(t, a(domInfo("example.com", "", "", "I-2")), "pendingDelete")
}

func TestExDateOffWire(t *testing.T) {
	s, _, conn := transferFixture(t, exDateCfg(t, ""))
	a := conn("reg-a")
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)
	require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-1")), `code="1000"`)
	orig := exDateOf(t, a(domInfo("example.com", "", "", "I-0")))
	_, err := s.AdvanceBy("+367d")
	require.NoError(t, err)
	info := a(domInfo("example.com", "", "", "I-1"))
	assert.Equal(t, orig, exDateOf(t, info))
	assert.NotContains(t, info, "pendingDelete")
	assert.NotContains(t, info, "autoRenewPeriod")
}
