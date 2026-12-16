//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/profile"
)

func userProf(t *testing.T, y string) *profile.Profile {
	t.Helper()
	p, err := profile.ParseUser("acme.yaml", []byte(y))
	require.NoError(t, err)
	return p
}

const fullDefaultsYAML = "name: acme\ndefaults:\n  transfer_lock: 1440h\n  contact_transfer: true\n  rgp: true\n  grace: true\n  exdate_mode: autorenew\n"

func TestUserProfileDefaultsApplied(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, fullDefaultsYAML)
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, 1440*time.Hour, s.cfg.TransferLock)
	assert.True(t, s.cfg.ContactTransfer)
	assert.True(t, s.cfg.RGP)
	assert.True(t, s.cfg.Grace)
	assert.Equal(t, "autorenew", s.cfg.ExDateMode)
	notes := s.ProfileNotes()
	assert.Contains(t, notes, "profile=acme: set transfer-lock=1440h0m0s (profile default)")
	assert.Contains(t, notes, "profile=acme: set contact-transfer=true (profile default)")
	assert.Contains(t, notes, "profile=acme: set rgp=true (profile default)")
	assert.Len(t, notes, 5)
	assert.Equal(t, "file", s.ProfileInfo().Source)
	assert.NotEmpty(t, s.ProfileInfo().Base)
}

func TestUserProfileExplicitWins(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, fullDefaultsYAML)
	cfg.Explicit = ExplicitSettings{TransferLock: true, ContactTransfer: true, Grace: true}
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Zero(t, s.cfg.TransferLock)
	assert.False(t, s.cfg.ContactTransfer)
	assert.False(t, s.cfg.Grace)
	assert.Contains(t, s.ProfileNotes(), "profile=acme: transfer-lock=1440h0m0s overridden by user (--transfer-lock=0s)")
	assert.Contains(t, s.ProfileNotes(), "profile=acme: contact-transfer=true overridden by user (--contact-transfer=false)")
}

func TestUserProfileGraceNeedsRGP(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, "name: acme\ndefaults:\n  grace: true\n")
	_, err := NewServer(cfg)
	require.ErrorIs(t, err, ErrGraceNeedsRGP)
	assert.Contains(t, err.Error(), "profile file")
	assert.Contains(t, err.Error(), "rgp")
	assert.Contains(t, err.Error(), "acme")

	cfg.Explicit.RGP, cfg.RGP = true, true
	_, err = NewServer(cfg)
	require.NoError(t, err)
}

func TestUserProfileConflicts(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, "name: acme\n")
	cfg.RegistryProfile = "nicat"
	_, err := NewServer(cfg)
	require.ErrorIs(t, err, ErrProfileConflict)

	cfg.RegistryProfile = ""
	cfg.Mode = ModeStateless
	_, err = NewServer(cfg)
	require.ErrorIs(t, err, ErrProfileStateless)
	assert.Contains(t, err.Error(), "profile acme ")
}

func TestUserProfileGreeting(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, "name: acme\n")
	g := dialServerRaw(t, startServer(t, New(cfg)))
	assert.Contains(t, g, `<svID>epp-mock acme: user-defined profile (file)</svID>`)
}

func TestUserProfilePollTemplateWire(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, "name: acme\ndefaults:\n  rgp: true\npoll_messages:\n  purge: \"Domain {name} purged & gone on {date}.\"\n")
	cfg.PollEvents = "purge"
	s, _, c := domainEnv(t, cfg)
	s.Clock().Advance(6 * day)
	deleteIt(t, c)
	s.Clock().Advance(40 * day)
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `purged &amp; gone on`)
	assert.Contains(t, got, `paResult="1"`)
}
