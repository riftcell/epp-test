//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func qStr(s string) *string { return &s }

func qSeedDomain(t *testing.T, s *Server) *store.Registry {
	t.Helper()
	r := s.registryFor("reg-a")
	_, err := r.CreateContact("reg-a", store.ContactCreate{
		ID:       "regc1",
		Postal:   []store.PostalInfoInput{{Type: "int", Name: qStr("Holder"), Addr: &store.AddrInput{City: qStr("Berlin"), CC: qStr("DE")}}},
		Email:    qStr("a@example.com"),
		AuthInfo: qStr("pw"),
	})
	require.NoError(t, err)
	_, err = r.CreateDomain("reg-a", store.DomainCreate{Name: "example.eu", Registrant: "regc1"})
	require.NoError(t, err)
	return r
}

func TestQuarantineConfigReachesStore(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateful
	cfg.Quarantine = 960 * time.Hour
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 960*time.Hour, s.registryOptions("k").Quarantine)
	assert.False(t, s.registryOptions("k").ScheduledDelete, "generic profile has no scheduled delete")
}

func TestQuarantineNoneOverridesBuiltIn(t *testing.T) {
	cfg := ldCfg(t, "eurid")
	cfg.Quarantine = DurationNone
	cfg.Explicit.Quarantine = true
	cfg.ExplicitSource = map[string]string{"quarantine": "flag"}
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Zero(t, s.registryOptions("k").Quarantine)
	assert.Equal(t, "flag", srcOf(s, "quarantine").Source)
	assert.True(t, s.registryOptions("k").ScheduledDelete)
}

func TestQuarantineLifecycleDefaultsEurid(t *testing.T) {
	s, err := NewServer(ldCfg(t, "eurid"))
	require.NoError(t, err)
	assert.Equal(t, 960*time.Hour, s.cfg.Quarantine)
	ls := srcOf(s, "quarantine")
	assert.Equal(t, "960h0m0s", ls.Value)
	assert.Equal(t, "lifecycle-defaults:eurid", ls.Source)

	cfg := ldCfg(t, "eurid")
	cfg.LifecycleDefaults = false
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Zero(t, s.cfg.Quarantine, "off without the switch")
}

func TestQuarantineProfileFilePrecedence(t *testing.T) {
	cfg := ldCfg(t, "eurid")
	cfg.RegistryProfile = ""
	cfg.UserProfile = userProf(t, "name: acme\nbase: eurid\ndefaults:\n  quarantine: 24h\n")
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 24*time.Hour, s.cfg.Quarantine)
	assert.Equal(t, "profile-file", srcOf(s, "quarantine").Source)

	cfg.Quarantine, cfg.Explicit.Quarantine = 48*time.Hour, true
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 48*time.Hour, s.cfg.Quarantine)

	cfg = ldCfg(t, "eurid")
	cfg.RegistryProfile = ""
	for _, v := range []string{"0", "none"} {
		cfg.UserProfile = userProf(t, "name: acme\nbase: eurid\ndefaults:\n  quarantine: "+v+"\n")
		s, err = NewServer(cfg)
		require.NoError(t, err)
		assert.Zero(t, s.cfg.Quarantine, v)
	}
}

func TestQuarantineProfileFileInvalid(t *testing.T) {
	_, err := profile.ParseUser("acme.yaml", []byte("name: acme\ndefaults:\n  quarantine: garbage\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "defaults.quarantine")
	_, err = profile.ParseUser("acme.yaml", []byte("name: acme\ndefaults:\n  quarantine: -5h\n"))
	require.Error(t, err)
}

func TestQuarantineConflictsWithRGP(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateful
	cfg.Quarantine = time.Hour
	cfg.RGP = true
	_, err := NewServer(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "quarantine")
	assert.Contains(t, err.Error(), "rgp")

	cfg.RGP, cfg.DeleteGrace = false, time.Hour
	_, err = NewServer(cfg)
	require.Error(t, err)
}

func TestQuarantineExpiryEurid(t *testing.T) {
	s, err := NewServer(ldCfg(t, "eurid"))
	require.NoError(t, err)
	r := qSeedDomain(t, s)
	_, err = s.Advance(366 * 24 * time.Hour)
	require.NoError(t, err)
	v, _, err := r.InfoDomain("reg-a", "example.eu", nil, "")
	require.NoError(t, err)
	assert.True(t, v.Quarantined)
	_, err = s.Advance(960 * time.Hour)
	require.NoError(t, err)
	_, _, err = r.InfoDomain("reg-a", "example.eu", nil, "")
	require.Error(t, err)
}

func TestQuarantineOffUnchanged(t *testing.T) {
	cfg := ldCfg(t, "eurid")
	cfg.Explicit.Quarantine, cfg.Quarantine = true, 0
	s, err := NewServer(cfg)
	require.NoError(t, err)
	r := qSeedDomain(t, s)
	_, err = s.Advance(366 * 24 * time.Hour)
	require.NoError(t, err)
	_, _, err = r.InfoDomain("reg-a", "example.eu", nil, "")
	require.Error(t, err, "expiry purges when quarantine is off")
}
