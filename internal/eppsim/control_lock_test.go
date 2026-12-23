//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

const lockSeedYAML = `
contacts:
  - id: regc1
    clID: u
    postalInfo:
      - type: int
        name: Test
        addr: {city: Berlin, cc: DE}
    email: a@example.com
domains:
  - name: seeded.example
    clID: u
    registrant: regc1
`

func TestServerLockRegistrarScope(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, lockSeedYAML))
	cfg.StateScope = ScopeRegistrar
	cfg.PollEvents = "all"
	s := New(cfg)
	require.NoError(t, s.LockDomain("u", "seeded.example"))
	r := s.registryFor("u")
	head, n, ok := r.PollReq("u")
	require.True(t, ok)
	assert.Equal(t, 1, n)
	assert.Contains(t, head.Text, "Registry lock applied")
	require.NoError(t, s.UnlockDomain("u", "seeded.example"))
	require.NoError(t, s.SuspendDomain("u", "seeded.example"))
	require.NoError(t, s.ReinstateDomain("u", "seeded.example"))
	assert.ErrorIs(t, s.LockDomain("", "seeded.example"), ErrNeedRegistrar)

	// unknown registrar: registry created lazily, domain not found
	err := s.LockDomain("zzz", "nope.example")
	var se *store.Error
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindNotFound, se.Kind)
}

func TestServerLockGlobalAndScopes(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, lockSeedYAML))
	cfg.PollEvents = "registry_lock"
	s := New(cfg)
	require.NoError(t, s.LockDomain("ignored", "seeded.example"))
	_, n, ok := s.global.PollReq("u")
	require.True(t, ok)
	assert.Equal(t, 1, n)

	cs := New(Config{StateScope: ScopeConnection, ClockStart: ctlStart})
	assert.ErrorIs(t, cs.LockDomain("u", "a.example"), ErrConnectionScope)
	assert.ErrorIs(t, cs.SuspendDomain("u", "a.example"), ErrConnectionScope)
	st := New(Config{Mode: ModeStateless})
	assert.ErrorIs(t, st.UnlockDomain("", "a.example"), ErrStateless)
	assert.ErrorIs(t, st.ReinstateDomain("", "a.example"), ErrStateless)
}
