//go:build unit

package main

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
)

func parseLife(t *testing.T, args ...string) (*options, error) {
	t.Helper()
	env, err := loadEnvDefaults()
	require.NoError(t, err)
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	o := registerFlags(fs, env)
	require.NoError(t, fs.Parse(args))
	return o, o.life.validate(*o.rgp)
}

func TestLifecycleFlagsDefaultsZero(t *testing.T) {
	o, err := parseLife(t)
	require.NoError(t, err)
	var cfg eppsim.Config
	o.life.apply(&cfg)
	assert.False(t, cfg.Grace)
	assert.Zero(t, cfg.AddGrace+cfg.RenewGrace+cfg.AutoRenewGrace+cfg.TransferGrace+cfg.TransferLock)
	assert.Empty(t, cfg.ExDateMode)
	assert.Empty(t, cfg.PollEvents)
	assert.False(t, cfg.ContactTransfer)
}

func TestLifecycleGraceNeedsRGP(t *testing.T) {
	_, err := parseLife(t, "--grace")
	require.ErrorContains(t, err, "--grace needs --rgp")

	o, err := parseLife(t, "--grace", "--rgp", "--add-grace", "24h", "--exdate-mode", "autorenew", "--poll-events", "all", "--contact-transfer", "--transfer-lock", "1h")
	require.NoError(t, err)
	var cfg eppsim.Config
	o.life.apply(&cfg)
	assert.True(t, cfg.Grace)
	assert.Equal(t, "autorenew", cfg.ExDateMode)
	assert.Equal(t, "all", cfg.PollEvents)
	assert.True(t, cfg.ContactTransfer)
}

func TestLifecycleNegativeDuration(t *testing.T) {
	_, err := parseLife(t, "--transfer-lock=-1s")
	require.ErrorContains(t, err, "--transfer-lock must not be negative")
}

func TestLifecycleEnv(t *testing.T) {
	t.Setenv(envExdateMode, "expire")
	t.Setenv(envRenewGrace, "2h")
	o, err := parseLife(t)
	require.NoError(t, err)
	assert.Equal(t, "expire", *o.life.exdateMode)
	assert.Equal(t, "2h0m0s", o.life.renewGrace.String())
}

// Every Phase 21 setting documented in docs/config-reference.md must exist as a flag.
func TestLifecycleFlagsRegistered(t *testing.T) {
	env, err := loadEnvDefaults()
	require.NoError(t, err)
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	registerFlags(fs, env)
	for _, name := range []string{"grace", "add-grace", "renew-grace", "autorenew-grace", "transfer-grace",
		"exdate-mode", "transfer-lock", "contact-transfer", "poll-events"} {
		assert.NotNil(t, fs.Lookup(name), "flag --%s", name)
	}
}
