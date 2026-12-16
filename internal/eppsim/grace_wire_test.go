//go:build unit

package eppsim

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const addStatus = `<rgp:rgpStatus s="addPeriod"/>`

func graceCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.RGP, cfg.Grace = true, true
	cfg.TransferLock = 60 * day
	cfg.TransferWindow = time.Hour
	return cfg
}

func TestGraceWire(t *testing.T) {
	s, _, conn := transferFixture(t, graceCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)

	// (1)+(2): create, info shows addPeriod, delete purges at once
	require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-1")), `code="1000"`)
	assert.Contains(t, a(domInfo("example.com", "", "", "I-1")), addStatus)
	assert.Contains(t, a(domDelete("example.com", "D-1")), `code="1000"`)
	got := a(domInfo("example.com", "", "", "I-2"))
	assert.Contains(t, got, `code="2303"`)
	assert.NotContains(t, got, "pendingDelete")

	// (3): add lapses, renew opens renewPeriod
	require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-2")), `code="1000"`)
	s.Clock().Advance(6 * day)
	assert.NotContains(t, a(domInfo("example.com", "", "", "I-3")), "rgpStatus")
	info := a(domInfo("example.com", "", "", "I-3b"))
	ex := exDateOf(t, info)
	require.Contains(t, a(domRenew("example.com", ex, "1", "y", "R-1")), `code="1000"`)
	assert.Contains(t, a(domInfo("example.com", "", "", "I-4")), `<rgp:rgpStatus s="renewPeriod"/>`)

	// (4): transfer lock
	s.Clock().Advance(4 * day) // day 10
	got = b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1"))
	assert.Contains(t, got, `code="2304"`)
	assert.Contains(t, got, "within 60 days")
	s.Clock().Advance(51 * day) // day 61
	got = b(domTransfer("example.com", "request", "pw-ex", "", "", "X-2"))
	assert.Contains(t, got, `code="1001"`)
	require.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-3")), `code="1000"`)
	assert.Contains(t, b(domInfo("example.com", "", "", "I-5")), `<rgp:rgpStatus s="transferPeriod"/>`)
	pw := domainPWRe.FindStringSubmatch(b(domInfo("example.com", "", "", "I-6")))
	require.NotNil(t, pw)
	got = a(domTransfer("example.com", "request", pw[1], "", "", "X-4"))
	assert.Contains(t, got, `code="2304"`)
	assert.Contains(t, got, "within 60 days")
}

var exDateRe = regexp.MustCompile(`<domain:exDate>(\d{4}-\d{2}-\d{2})`)

func exDateOf(t *testing.T, info string) string {
	t.Helper()
	m := exDateRe.FindStringSubmatch(info)
	require.NotNil(t, m, info)
	return m[1]
}
