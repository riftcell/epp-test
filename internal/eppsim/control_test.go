//go:build unit

package eppsim

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/seed"
)

const ctlSeedYAML = `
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

func mustSeed(t *testing.T, y string) *seed.Seed {
	t.Helper()
	sd, err := seed.Parse("test.yaml", []byte(y))
	require.NoError(t, err)
	return sd
}

var ctlStart = time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)

func ctlCfg(sd *seed.Seed) Config {
	return Config{ClockStart: ctlStart, RandSeed: 7, Seed: sd}
}

func TestNewServerInvalidSeed(t *testing.T) {
	bad := mustSeed(t, "domains:\n  - name: x.example\n    registrant: nobody\n")
	s, err := NewServer(ctlCfg(bad))
	require.Error(t, err)
	assert.Nil(t, s)
	var se *SeedError
	require.True(t, errors.As(err, &se))
	assert.Contains(t, err.Error(), "nobody")
	assert.PanicsWithValue(t, "eppsim.New: "+err.Error(), func() { New(ctlCfg(bad)) })
}

func TestSeedLoadedPerScope(t *testing.T) {
	for _, sc := range []StateScope{ScopeGlobal, ScopeRegistrar, ScopeConnection} {
		cfg := ctlCfg(mustSeed(t, ctlSeedYAML))
		cfg.StateScope = sc
		s := New(cfg)
		for _, id := range []string{"a", "b"} {
			snap := s.registryFor(id).Snapshot()
			assert.Len(t, snap.Domains, 1, string(sc))
			assert.Len(t, snap.Contacts, 1, string(sc))
		}
	}
}

func TestSeedAuthInfoStreamsAndDeterminism(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, ctlSeedYAML))
	cfg.StateScope = ScopeRegistrar
	s1, s2 := New(cfg), New(cfg)
	a1 := s1.registryFor("a").Snapshot().Domains[0].AuthInfo
	b1 := s1.registryFor("b").Snapshot().Domains[0].AuthInfo
	a2 := s2.registryFor("a").Snapshot().Domains[0].AuthInfo
	assert.NotEmpty(t, a1)
	assert.NotEqual(t, a1, b1)
	assert.Equal(t, a1, a2)
}

func TestStatelessSeedIgnored(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, ctlSeedYAML))
	cfg.Mode = ModeStateless
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Empty(t, s.global.Snapshot().Domains)
}

func TestControlStateless(t *testing.T) {
	s := New(Config{Mode: ModeStateless})
	assert.ErrorIs(t, s.Reset(), ErrStateless)
	assert.ErrorIs(t, s.ResetWithSeed(nil), ErrStateless)
	_, err := s.Advance(time.Second)
	assert.ErrorIs(t, err, ErrStateless)
	_, err = s.AdvanceBy("+1d")
	assert.ErrorIs(t, err, ErrStateless)
	_, err = s.SetClock(ctlStart)
	assert.ErrorIs(t, err, ErrStateless)
	_, err = s.Enqueue("u", "x", "")
	assert.ErrorIs(t, err, ErrStateless)
	assert.ErrorIs(t, s.SetServerStatus("", "a.example", "serverHold"), ErrStateless)
	assert.ErrorIs(t, s.ClearServerStatus("", "a.example", "serverHold"), ErrStateless)
	_, err = s.State("")
	assert.ErrorIs(t, err, ErrStateless)
	assert.False(t, s.Now().IsZero())
}

func TestControlScopeErrors(t *testing.T) {
	s := New(Config{StateScope: ScopeConnection, ClockStart: ctlStart})
	_, err := s.Enqueue("u", "x", "")
	assert.ErrorIs(t, err, ErrConnectionScope)
	assert.ErrorIs(t, s.SetServerStatus("u", "a.example", "serverHold"), ErrConnectionScope)
	st, err := s.State("")
	require.NoError(t, err)
	require.NotNil(t, st.Clock)
	assert.Empty(t, st.Domains)

	r := New(Config{StateScope: ScopeRegistrar, ClockStart: ctlStart})
	_, err = r.Enqueue("", "x", "")
	assert.ErrorIs(t, err, ErrNeedRegistrar)
	assert.ErrorIs(t, r.SetServerStatus("", "a.example", "serverHold"), ErrNeedRegistrar)
	_, err = r.State("")
	assert.ErrorIs(t, err, ErrNeedRegistrar)
}

func TestControlClock(t *testing.T) {
	s := New(ctlCfg(nil))
	_, err := s.Advance(-time.Second)
	assert.ErrorIs(t, err, ErrNegativeDuration)
	got, err := s.AdvanceBy("+1m")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 2, 28, 10, 0, 0, 0, time.UTC), got)
	_, err = s.AdvanceBy("-1d")
	assert.ErrorIs(t, err, ErrNegativeDuration)
	got, err = s.SetClock(ctlStart.Add(-48 * time.Hour))
	require.NoError(t, err)
	assert.Equal(t, ctlStart.Add(-48*time.Hour), got)
	assert.Equal(t, got, s.Now())
}

func TestControlEnqueueAndState(t *testing.T) {
	s := New(ctlCfg(mustSeed(t, ctlSeedYAML)))
	m, err := s.Enqueue("u", "hello", "")
	require.NoError(t, err)
	assert.Equal(t, "u", m.Registrar)
	assert.NotEmpty(t, m.ID)
	require.NoError(t, s.SetServerStatus("", "seeded.example", "serverHold"))
	st, err := s.State("")
	require.NoError(t, err)
	assert.Equal(t, "frozen", st.Clock.Mode)
	require.Len(t, st.Domains, 1)
	assert.Contains(t, st.Domains[0].Statuses, "serverHold")
	assert.Len(t, st.Messages, 1)
	require.NoError(t, s.ClearServerStatus("", "seeded.example", "serverHold"))
}

func TestResetWithSeedValidation(t *testing.T) {
	s := New(ctlCfg(mustSeed(t, ctlSeedYAML)))
	bad := mustSeed(t, "domains:\n  - name: x.example\n    registrant: nobody\n")
	err := s.ResetWithSeed(bad)
	var se *SeedError
	require.True(t, errors.As(err, &se))
	assert.Len(t, s.global.Snapshot().Domains, 1) // unchanged

	other := mustSeed(t, "contacts:\n  - id: regc2\n    clID: u\n    postalInfo:\n      - type: int\n        name: T\n        addr: {city: B, cc: DE}\n    email: b@example.com\n")
	require.NoError(t, s.ResetWithSeed(other))
	assert.Empty(t, s.global.Snapshot().Domains)
	s.svTRID.Store(5)
	require.NoError(t, s.Reset())
	assert.Empty(t, s.global.Snapshot().Domains)
	assert.Len(t, s.global.Snapshot().Contacts, 1)
	assert.Equal(t, int64(0), s.svTRID.Load())
}

const ctlPDSeedYAML = ctlSeedYAML + `    statuses: [pendingDelete]
    deleteAt: "-3d"
`

func ctlHasDomain(t *testing.T, s *Server) bool {
	t.Helper()
	st, err := s.State("")
	require.NoError(t, err)
	return len(st.Domains) > 0
}

func TestAdvanceSettleDefaultUnchanged(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, ctlPDSeedYAML))
	s := New(cfg)
	_, err := s.Advance(time.Hour)
	require.NoError(t, err)
	assert.True(t, ctlHasDomain(t, s), "all lifecycle options off: Advance does not settle (v1.4 behaviour)")
}

func TestAdvanceSettlesWithDeleteGraceOnly(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, ctlPDSeedYAML))
	cfg.DeleteGrace = 24 * time.Hour
	s := New(cfg)
	_, err := s.Advance(time.Hour)
	require.NoError(t, err)
	assert.False(t, ctlHasDomain(t, s), "delete grace on: due purge applied by Advance")
}

func TestAdvanceSettlesWhenLifecycleActive(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, ctlPDSeedYAML))
	cfg.DeleteGrace = 24 * time.Hour
	cfg.RGP, cfg.Grace = true, true
	cfg.RGPRedemption = 24 * time.Hour
	cfg.RGPPendingDelete = 24 * time.Hour
	s := New(cfg)
	assert.True(t, ctlHasDomain(t, s))
	_, err := s.Advance(10 * 24 * time.Hour)
	require.NoError(t, err)
	assert.False(t, ctlHasDomain(t, s), "lifecycle active: due purge applied by Advance")
}
