//go:build unit

package profile

import (
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func keys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestLifecycleSetGeneric(t *testing.T) {
	p, err := Get("generic")
	require.NoError(t, err)
	assert.Nil(t, p.LifecycleSet())
}

func TestLifecycleSetValues(t *testing.T) {
	dur := func(d time.Duration) *time.Duration { return &d }
	ix, err := Get("internetx")
	require.NoError(t, err)
	v := ix.LifecycleSet().Values
	require.NotNil(t, v.Grace)
	assert.True(t, *v.Grace)
	assert.Equal(t, dur(120*time.Hour), v.AddGrace)
	assert.Equal(t, dur(120*time.Hour), v.RenewGrace)
	assert.Equal(t, dur(720*time.Hour), v.AutoRenewGrace)
	assert.Equal(t, dur(120*time.Hour), v.TransferGrace)
	assert.Equal(t, "autorenew", *v.ExDateMode)
	assert.Equal(t, dur(1440*time.Hour), v.TransferLock)
	assert.Equal(t, dur(120*time.Hour), v.TransferWindow)
	assert.True(t, *v.RGP)
	assert.Nil(t, v.AuthInfoTTL)

	na, err := Get("nicat")
	require.NoError(t, err)
	v = na.LifecycleSet().Values
	assert.Equal(t, "autorenew", *v.ExDateMode)
	assert.Equal(t, store.DurationNone, *v.TransferLock)
	assert.Equal(t, 504*time.Hour, *v.AuthInfoTTL)
	assert.Equal(t, "[nicat.authinfo.ttl] authInfo expired: valid for 21 days after it was set", v.AuthInfoTTLReason)
	assert.Nil(t, v.Grace)
	assert.Zero(t, na.Defaults().AuthInfoTTL, "unconditional defaults stay untouched")

	eu, err := Get("eurid")
	require.NoError(t, err)
	v = eu.LifecycleSet().Values
	assert.Equal(t, "expire", *v.ExDateMode)
	assert.Equal(t, store.DurationNone, *v.TransferLock)
	assert.Equal(t, 960*time.Hour, *v.AuthInfoTTL)
	assert.Contains(t, v.AuthInfoTTLReason, "[eurid.authinfo.ttl]")
	assert.Nil(t, v.Grace)
}

func TestLifecycleSetGate(t *testing.T) {
	want := map[string][]string{
		"nicat":     {"auth-info-ttl", "exdate-mode"},
		"eurid":     {"auth-info-ttl", "exdate-mode", "quarantine"},
		"internetx": {"add-grace", "autorenew-grace", "exdate-mode", "grace", "renew-grace", "rgp", "transfer-grace", "transfer-lock", "transfer-window"},
	}
	for name, active := range want {
		t.Run(name, func(t *testing.T) {
			p, err := Get(name)
			require.NoError(t, err)
			assert.Nil(t, p.Defaults().Lifecycle)
			s := p.LifecycleSet()
			require.NotNil(t, s)
			l, err := LedgerFor(name)
			require.NoError(t, err)
			byID := map[string]Rule{}
			for _, r := range l.Rules {
				byID[r.ID] = r
			}
			check := func(id string) {
				r, ok := byID[id]
				require.True(t, ok, "rule %s missing", id)
				assert.NotEqual(t, Verified, r.Confidence)
			}
			for setting, ids := range s.Cites {
				assert.NotEmpty(t, ids, setting)
				for _, id := range ids {
					check(id)
				}
			}
			for _, id := range s.Notes {
				check(id)
			}
			assert.Equal(t, active, keys(s.Active()))
		})
	}
	ix, _ := Get("internetx")
	l, _ := LedgerFor("internetx")
	for _, r := range l.Rules {
		switch r.ID {
		case "internetx.lifecycle.transfer-lock", "internetx.lifecycle.renew-grace", "internetx.lifecycle.transfer-grace":
			assert.Equal(t, Guess, r.Confidence, r.ID)
		}
	}
	_ = ix
}

func TestLifecycleDataRequiresCitation(t *testing.T) {
	_, err := parseData("nicat", []byte("name: nicat\nlifecycle_defaults:\n  transfer_lock: {value: none, rules: []}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cites no ledger rule")
	_, err = parseData("nicat", []byte("name: nicat\nlifecycle_defaults:\n  transfer_lock: {value: -5h, rules: [nicat.a.b]}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), ">= 0 or none")
}
