//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cleanupSeedYAML = `
contacts:
  - id: regc1
    clID: u
    postalInfo: [{type: int, name: Test, addr: {city: Berlin, cc: DE}}]
    email: a@example.com
  - id: free1
    clID: u
    postalInfo: [{type: int, name: Test, addr: {city: Berlin, cc: DE}}]
    email: a@example.com
  - id: free2
    clID: v
    postalInfo: [{type: int, name: Test, addr: {city: Berlin, cc: DE}}]
    email: a@example.com
domains:
  - name: seeded.example
    clID: u
    registrant: regc1
`

func TestServerCleanupGlobalScope(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, cleanupSeedYAML))
	cfg.PollEvents = "contact_cleanup"
	s := New(cfg)
	got, err := s.CleanupContacts("u")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"u": {"free1"}}, got)
	got, err = s.CleanupContacts("")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"v": {"free2"}}, got)
	_, n, ok := s.global.PollReq("v")
	require.True(t, ok)
	assert.Equal(t, 1, n)
}

func TestServerCleanupRegistrarScope(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, cleanupSeedYAML))
	cfg.StateScope = ScopeRegistrar
	cfg.PollEvents = "contact_cleanup"
	s := New(cfg)
	s.registryFor("u")
	s.registryFor("w")
	got, err := s.CleanupContacts("u")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"u": {"free1"}, "v": {"free2"}}, got)
	// w untouched until an unfiltered call hits every registry
	got, err = s.CleanupContacts("")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"u": {"free1"}, "v": {"free2"}}, got)
}

func TestServerCleanupScopeErrors(t *testing.T) {
	cfg := ctlCfg(nil)
	cfg.StateScope = ScopeConnection
	_, err := New(cfg).CleanupContacts("")
	assert.ErrorIs(t, err, ErrConnectionScope)
	cfg = ctlCfg(nil)
	cfg.Mode = ModeStateless
	_, err = New(cfg).CleanupContacts("")
	assert.ErrorIs(t, err, ErrStateless)
}

func TestServerCleanupIntervalOnClockMove(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, cleanupSeedYAML))
	cfg.ContactCleanupInterval = 24 * time.Hour
	s := New(cfg)
	_, aerr := s.Advance(25 * time.Hour)
	require.NoError(t, aerr)
	got, err := s.CleanupContacts("")
	require.NoError(t, err)
	assert.Empty(t, got) // the clock move already cleaned
}
