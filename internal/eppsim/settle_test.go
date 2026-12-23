//go:build unit

package eppsim

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestSettleTransferEagerGlobalScope(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.TransferWindow = 15 * time.Second
	s, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	snap := s.global.Snapshot()
	require.Len(t, snap.Transfers, 1)
	_, err := s.Advance(15 * time.Second)
	require.NoError(t, err)
	snap = s.global.Snapshot() // Snapshot never settles lazily, so this proves the eager path
	assert.Empty(t, snap.Transfers)
	require.Len(t, snap.Domains, 1)
	assert.Equal(t, "reg-b", snap.Domains[0].ClID)
}

// ownedDomainRegistries returns the registries of every live record.
func liveRecRegs(s *Server) []*store.Registry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*store.Registry
	for _, rec := range s.conns {
		if rec.reg != nil && !rec.ended {
			out = append(out, rec.reg)
		}
	}
	return out
}

func renewCfg(t *testing.T, sc StateScope) Config {
	cfg := fixedCfg(t)
	cfg.StateScope = sc
	cfg.ExDateMode = "autorenew"
	return cfg
}

func TestSettleAdvanceReachesScopes(t *testing.T) {
	for _, sc := range []StateScope{ScopeGlobal, ScopeRegistrar, ScopeConnection} {
		t.Run(string(sc), func(t *testing.T) {
			s, _, conn := transferFixture(t, renewCfg(t, sc))
			a := conn("reg-a")
			seedExample(t, a)
			regs := liveRecRegs(s)
			require.Len(t, regs, 1)
			before := regs[0].Snapshot().Domains[0].ExDate
			_, err := s.AdvanceBy("+400d")
			require.NoError(t, err)
			after := regs[0].Snapshot().Domains[0].ExDate
			assert.True(t, after.After(before), "exDate must renew without any command: %s -> %s", before, after)
		})
	}
}

func TestSettleExplicit(t *testing.T) {
	s, _, conn := transferFixture(t, renewCfg(t, ScopeConnection))
	a := conn("reg-a")
	seedExample(t, a)
	reg := liveRecRegs(s)[0]
	before := reg.Snapshot().Domains[0].ExDate
	s.Clock().Advance(400 * 24 * time.Hour) // clock moved directly, nothing settled yet
	require.NoError(t, s.Settle())
	assert.True(t, reg.Snapshot().Domains[0].ExDate.After(before))
	require.NoError(t, s.Settle(), "nothing due is a no-op")
}

func TestSettleStateless(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateless
	s := New(cfg)
	assert.ErrorIs(t, s.Settle(), ErrStateless)
}

func TestSettleLeavesManualStateWithoutLifecycle(t *testing.T) {
	s, _, conn := transferFixture(t, fixedCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	_, err := s.Advance(24 * time.Hour)
	require.NoError(t, err)
	assert.Len(t, s.global.Snapshot().Transfers, 1)
}

func TestSettleConcurrentNoDeadlock(t *testing.T) {
	s, addr, _ := transferFixture(t, renewCfg(t, ScopeConnection))
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_, _ = s.Advance(time.Hour) //nolint:errcheck // stress only
			_ = s.Settle()              //nolint:errcheck // stress only
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			c := connAs(t, addr, "reg-a")
			_ = c.Close() //nolint:errcheck // stress only
		}
	}()
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("deadlock")
	}
}
