//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func ldCfg(t *testing.T, name string) Config {
	t.Helper()
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateful
	cfg.RegistryProfile = name
	cfg.LifecycleDefaults = true
	return cfg
}

func srcOf(s *Server, setting string) LifecycleSource {
	for _, x := range s.LifecycleSources() {
		if x.Setting == setting {
			return x
		}
	}
	return LifecycleSource{}
}

func TestLifecycleDefaultsInternetxValues(t *testing.T) {
	s, err := NewServer(ldCfg(t, "internetx"))
	require.NoError(t, err)
	c := s.cfg
	assert.True(t, c.Grace)
	assert.True(t, c.RGP)
	assert.Equal(t, 120*time.Hour, c.AddGrace)
	assert.Equal(t, 120*time.Hour, c.RenewGrace)
	assert.Equal(t, 720*time.Hour, c.AutoRenewGrace)
	assert.Equal(t, 120*time.Hour, c.TransferGrace)
	assert.Equal(t, "autorenew", c.ExDateMode)
	assert.Equal(t, 1440*time.Hour, c.TransferLock)
	assert.Equal(t, 120*time.Hour, c.TransferWindow)
	assert.Equal(t, "lifecycle-defaults:internetx", srcOf(s, "add-grace").Source)
	assert.Equal(t, "default", srcOf(s, "rgp-redemption").Source)
	srcs := s.LifecycleSources()
	require.Len(t, srcs, 18)
	assert.Equal(t, "grace", srcs[0].Setting)
	assert.Equal(t, "auth-info-ttl", srcs[17].Setting)
}

func TestLifecycleDefaultsExplicitZeroAndNone(t *testing.T) {
	cfg := ldCfg(t, "internetx")
	cfg.Explicit.AddGrace = true
	cfg.ExplicitSource = map[string]string{"add-grace": "flag"}
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Zero(t, s.cfg.AddGrace)
	assert.Contains(t, s.ProfileNotes(), "profile=internetx: add-grace=120h0m0s overridden by user (--add-grace=0s)")
	assert.Equal(t, LifecycleSource{"add-grace", "0s", "flag"}, srcOf(s, "add-grace"))

	cfg.AddGrace = DurationNone
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, store.DurationNone, s.cfg.AddGrace)
	assert.Equal(t, "none", srcOf(s, "add-grace").Value)
}

func TestLifecycleDefaultsExplicitRGPFalseErrors(t *testing.T) {
	cfg := ldCfg(t, "internetx")
	cfg.Explicit.RGP = true
	_, err := NewServer(cfg)
	require.ErrorIs(t, err, ErrGraceNeedsRGP)
	assert.Contains(t, err.Error(), "--lifecycle-defaults")
}

func TestLifecycleDefaultsTransferWindowExplicit(t *testing.T) {
	cfg := ldCfg(t, "internetx")
	cfg.TransferWindow = 30 * time.Second
	cfg.TransferWindowExplicit = true
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, s.cfg.TransferWindow)
	assert.Contains(t, s.ProfileNotes(), "profile=internetx: transfer-window=120h0m0s overridden by user (--transfer-window=30s)")
	assert.Equal(t, "option", srcOf(s, "transfer-window").Source)
}

func TestLifecycleDefaultsNicatTTLOnlyWithSwitch(t *testing.T) {
	s, err := NewServer(ldCfg(t, "nicat"))
	require.NoError(t, err)
	assert.Equal(t, 504*time.Hour, s.authInfoTTL)
	assert.Equal(t, "[nicat.authinfo.ttl] authInfo expired: valid for 21 days after it was set", s.authInfoTTLReason)
	assert.Equal(t, "lifecycle-defaults:nicat", srcOf(s, "auth-info-ttl").Source)

	cfg := ldCfg(t, "nicat")
	cfg.LifecycleDefaults = false
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Zero(t, s.authInfoTTL)
	assert.True(t, s.transferImmediate)
	assert.Nil(t, s.LifecycleSources())

	cfg.LifecycleDefaults = true
	cfg.TransferWindowExplicit = true
	cfg.TransferWindow = time.Hour
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.False(t, s.transferImmediate)
}

func TestLifecycleDefaultsEurid(t *testing.T) {
	s, err := NewServer(ldCfg(t, "eurid"))
	require.NoError(t, err)
	assert.Equal(t, "expire", s.cfg.ExDateMode)
	assert.Equal(t, 960*time.Hour, s.authInfoTTL)
	assert.Equal(t, 960*time.Hour, s.cfg.Quarantine)
	cfg := ldCfg(t, "eurid")
	cfg.LifecycleDefaults = false
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 960*time.Hour, s.authInfoTTL)
}

func TestLifecycleDefaultsUserFileBasePrecedence(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateful
	cfg.UserProfile = userProf(t, "name: acme\nbase: internetx\ndefaults:\n  add_grace: 168h\n  exdate_mode: \"off\"\n")
	cfg.LifecycleDefaults = true
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 168*time.Hour, s.cfg.AddGrace)
	assert.Equal(t, "profile-file", srcOf(s, "add-grace").Source)
	assert.Equal(t, "profile-file", srcOf(s, "exdate-mode").Source)
	assert.Equal(t, 120*time.Hour, s.cfg.RenewGrace)
	assert.Equal(t, "lifecycle-defaults:internetx", srcOf(s, "renew-grace").Source)

	cfg.UserProfile = userProf(t, "name: acme\nbase: internetx\ndefaults:\n  add_grace: 168h\n")
	cfg.LifecycleDefaults = false
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 168*time.Hour, s.cfg.AddGrace)
	assert.Zero(t, s.cfg.RenewGrace)
}

func TestLifecycleDefaultsUserFileGenericAllowed(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateful
	cfg.UserProfile = userProf(t, "name: acme\ndefaults:\n  rgp: true\n")
	cfg.LifecycleDefaults = true
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.True(t, s.cfg.RGP)
}

func TestLifecycleDefaultsRefused(t *testing.T) {
	for _, name := range []string{"", "generic"} {
		cfg := ldCfg(t, name)
		_, err := NewServer(cfg)
		require.ErrorIs(t, err, ErrLifecycleDefaultsNoProfile)
	}
	cfg := ldCfg(t, "internetx")
	cfg.Mode = ModeStateless
	_, err := NewServer(cfg)
	require.ErrorIs(t, err, ErrLifecycleDefaultsStateless)
	require.ErrorIs(t, CheckLifecycleDefaults("nicat", nil, ModeStateless), ErrLifecycleDefaultsStateless)
	require.NoError(t, CheckLifecycleDefaults("nicat", nil, ModeStateful))
}

func TestLifecycleDefaultsNoneNormalisedToZero(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateful
	cfg.TransferLock = DurationNone
	cfg.DeleteGrace = DurationNone
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Zero(t, s.cfg.TransferLock)
	assert.Zero(t, s.cfg.DeleteGrace)
}
