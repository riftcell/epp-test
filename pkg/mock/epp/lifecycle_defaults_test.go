//go:build unit

package epp_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/pkg/mock/epp"
)

// ldWindows creates new.example as registrar u and returns the grace window lengths by type.
func ldWindows(t *testing.T, opts ...epp.SimOption) map[string]time.Duration {
	t.Helper()
	opts = append([]epp.SimOption{epp.WithSeedYAML([]byte(simSeed)), epp.WithClockStart(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))}, opts...)
	sim := epp.NewSimServer(t, opts...)
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	r := c.mustSend(eppOpen + `<create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>new.example</domain:name>` +
		`<domain:period unit="y">1</domain:period><domain:registrant>con1</domain:registrant>` +
		`<domain:authInfo><domain:pw>abc123XYZ</domain:pw></domain:authInfo></domain:create></create>` + eppClose("cr1"))
	require.Contains(t, r, `code="1000"`)
	st, err := sim.State("")
	require.NoError(t, err)
	out := map[string]time.Duration{}
	for _, d := range st.Domains {
		if d.Name != "new.example" {
			continue
		}
		for _, g := range d.Grace {
			end, err := time.Parse(time.RFC3339, string(g.End))
			require.NoError(t, err, string(g.End))
			out[g.Type] = end.Sub(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		}
	}
	return out
}

func TestLifecycleDefaultsGraceNoneConstant(t *testing.T) {
	assert.Equal(t, eppsim.DurationNone, epp.GraceNone)
	assert.Equal(t, store.DurationNone, epp.GraceNone)
}

func TestLifecycleDefaultsOffIsV14(t *testing.T) {
	assert.Empty(t, ldWindows(t, epp.WithProfile("internetx")))
}

func TestLifecycleDefaultsInternetxOpensAddPeriod(t *testing.T) {
	w := ldWindows(t, epp.WithProfile("internetx"), epp.WithLifecycleDefaults())
	assert.Equal(t, 120*time.Hour, w["addPeriod"])
}

func TestLifecycleDefaultsWithGraceBothOrders(t *testing.T) {
	add := 7 * 24 * time.Hour
	for name, opts := range map[string][]epp.SimOption{
		"before": {epp.WithProfile("internetx"), epp.WithGrace(add, 0, 0, 0), epp.WithLifecycleDefaults()},
		"after":  {epp.WithProfile("internetx"), epp.WithLifecycleDefaults(), epp.WithGrace(add, 0, 0, 0)},
	} {
		t.Run(name, func(t *testing.T) {
			w := ldWindows(t, opts...)
			assert.Equal(t, add, w["addPeriod"])
		})
	}
}

func TestLifecycleDefaultsGraceNoneAddOff(t *testing.T) {
	w := ldWindows(t, epp.WithProfile("internetx"), epp.WithLifecycleDefaults(), epp.WithGrace(epp.GraceNone, 0, 0, 0))
	assert.NotContains(t, w, "addPeriod")
}

const ldCreate = eppOpen + `<create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>new.example</domain:name>` +
	`<domain:period unit="y">1</domain:period><domain:registrant>con1</domain:registrant>` +
	`<domain:authInfo><domain:pw>abc123XYZ</domain:pw></domain:authInfo></domain:create></create>` + `<clTRID>cr</clTRID></command></epp>`

func TestLifecycleDefaultsTransferLockExplicit(t *testing.T) {
	transfer := func(opts ...epp.SimOption) string {
		opts = append([]epp.SimOption{epp.WithSeedYAML([]byte(simSeed)), epp.WithProfile("internetx"), epp.WithLifecycleDefaults()}, opts...)
		sim := epp.NewSimServer(t, opts...)
		u := dialSim(t, sim.Addr(), sim)
		u.login()
		require.Contains(t, u.mustSend(ldCreate), `code="1000"`)
		_, err := sim.Advance(24 * time.Hour)
		require.NoError(t, err)
		c := dialSim(t, sim.Addr(), sim)
		require.Contains(t, c.loginAs("b", domainSvc), `code="1000"`)
		return c.transferRequest("new.example", "abc123XYZ")
	}
	assert.NotContains(t, transfer(), `code="1001"`, "set lock of 60d refuses a transfer after one day")
	assert.Contains(t, transfer(epp.WithTransferLock(epp.GraceNone)), `code="1001"`)
	assert.Contains(t, transfer(epp.WithTransferLock(0)), `code="1001"`)
}

func TestLifecycleDefaultsExplicitRGPFalseFails(t *testing.T) {
	assert.True(t, newSim(t, epp.WithProfile("internetx"), epp.WithLifecycleDefaults(), epp.WithRGP(false)))
}

func TestLifecycleDefaultsNeedsProfile(t *testing.T) {
	assert.True(t, newSim(t, epp.WithLifecycleDefaults()))
	assert.True(t, newSim(t, epp.WithProfile("generic"), epp.WithLifecycleDefaults()))
	assert.False(t, newSim(t, epp.WithProfile("nicat"), epp.WithLifecycleDefaults()))
}

func TestLifecycleDefaultsExpiryModeExplicit(t *testing.T) {
	exDate := func(opts ...epp.SimOption) time.Time {
		opts = append([]epp.SimOption{epp.WithSeedYAML([]byte(simSeed)), epp.WithProfile("internetx"), epp.WithLifecycleDefaults()}, opts...)
		sim := epp.NewSimServer(t, opts...)
		c := dialSim(t, sim.Addr(), sim)
		c.login()
		require.Contains(t, c.mustSend(ldCreate), `code="1000"`)
		_, err := sim.Advance(370 * 24 * time.Hour)
		require.NoError(t, err)
		require.NoError(t, sim.Settle())
		st, err := sim.State("")
		require.NoError(t, err)
		for _, d := range st.Domains {
			if d.Name == "new.example" {
				ex, err := time.Parse(time.RFC3339, string(d.ExDate))
				require.NoError(t, err)
				return ex
			}
		}
		t.Fatal("domain missing")
		return time.Time{}
	}
	set := exDate()
	off := exDate(epp.WithExpiryMode("off"))
	assert.True(t, set.After(off), "autorenew from the set extends exDate, explicit off does not: %s vs %s", set, off)
}
