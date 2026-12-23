//go:build unit

package main

import (
	"bytes"
	"flag"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/store"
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

// TestUsageDefaultsGolden pins the flag usage text (names, defaults, help strings) to the v1.4 output.
func TestUsageDefaultsGolden(t *testing.T) {
	env, err := loadEnvDefaults()
	require.NoError(t, err)
	var buf bytes.Buffer
	fs := flag.NewFlagSet("mock-epp-server", flag.ContinueOnError)
	fs.SetOutput(&buf)
	registerFlags(fs, env)
	fs.PrintDefaults()
	const golden = "testdata/usage_v14.txt"
	if os.Getenv("UPDATE_USAGE_GOLDEN") != "" {
		require.NoError(t, os.WriteFile(golden, buf.Bytes(), 0o644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	assert.Equal(t, string(want), buf.String())
}

func TestPollEventPanDataFlagEnv(t *testing.T) {
	var cfg eppsim.Config
	o, err := parseLife(t)
	require.NoError(t, err)
	o.life.apply(&cfg)
	assert.False(t, cfg.PollEventPanData)

	o, err = parseLife(t, "--poll-event-pandata")
	require.NoError(t, err)
	o.life.apply(&cfg)
	assert.True(t, cfg.PollEventPanData)

	t.Setenv(envPollEventPanData, "true")
	o, err = parseLife(t)
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.life.apply(&cfg)
	assert.True(t, cfg.PollEventPanData)

	o, err = parseLife(t, "--poll-event-pandata=false")
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.life.apply(&cfg)
	assert.False(t, cfg.PollEventPanData, "flag wins over env")
}

func TestPollEventsRegistryClassesParse(t *testing.T) {
	o, err := parseLife(t, "--poll-events", "registry_lock,contact_cleanup")
	require.NoError(t, err)
	var cfg eppsim.Config
	o.life.apply(&cfg)
	assert.Equal(t, "registry_lock,contact_cleanup", cfg.PollEvents)
	_, err = eppsim.NewServer(eppsim.Config{PollEvents: "bogus"})
	require.ErrorContains(t, err, "contact_cleanup or all")
}

func TestContactCleanupIntervalFlagEnv(t *testing.T) {
	apply := func(args ...string) (eppsim.Config, error) {
		o, err := parseLife(t, rewriteNoneArgs(args)...)
		var cfg eppsim.Config
		if err == nil {
			o.life.apply(&cfg)
		}
		return cfg, err
	}
	cfg, err := apply("--contact-cleanup-interval=24h")
	require.NoError(t, err)
	assert.Equal(t, 24*time.Hour, cfg.ContactCleanupInterval)
	cfg, err = apply("--contact-cleanup-interval=none")
	require.NoError(t, err)
	assert.Equal(t, store.DurationNone, cfg.ContactCleanupInterval)
	cfg, err = apply("--contact-cleanup-interval=0")
	require.NoError(t, err)
	assert.Zero(t, cfg.ContactCleanupInterval)
	_, err = apply("--contact-cleanup-interval=-1h")
	require.ErrorContains(t, err, "--contact-cleanup-interval must not be negative")

	t.Setenv(envContactCleanupInterval, "12h")
	cfg, err = apply()
	require.NoError(t, err)
	assert.Equal(t, 12*time.Hour, cfg.ContactCleanupInterval)
	cfg, err = apply("--contact-cleanup-interval=1h")
	require.NoError(t, err)
	assert.Equal(t, time.Hour, cfg.ContactCleanupInterval)
	t.Setenv(envContactCleanupInterval, "none")
	cfg, err = apply()
	require.NoError(t, err)
	assert.Equal(t, store.DurationNone, cfg.ContactCleanupInterval)
}

func TestContactCleanupIntervalInvalid(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	env, err := loadEnvDefaults()
	require.NoError(t, err)
	registerFlags(fs, env)
	require.Error(t, fs.Parse([]string{"--contact-cleanup-interval=abc"}))
	t.Setenv(envContactCleanupInterval, "abc")
	_, err = loadEnvDefaults()
	require.Error(t, err)
}

func TestPendingActionsFlagEnv(t *testing.T) {
	var cfg eppsim.Config
	o, err := parseLife(t, "--pending-actions", "create,renew")
	require.NoError(t, err)
	o.life.apply(&cfg)
	assert.Equal(t, "create,renew", cfg.PendingActions)

	t.Setenv(envPendingActions, "all")
	o, err = parseLife(t)
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.life.apply(&cfg)
	assert.Equal(t, "all", cfg.PendingActions)

	o, err = parseLife(t, "--pending-actions", "update")
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.life.apply(&cfg)
	assert.Equal(t, "update", cfg.PendingActions, "flag wins over env")

	_, err = eppsim.NewServer(eppsim.Config{PendingActions: "bogus"})
	require.ErrorContains(t, err, "create, renew, transfer, update or all")
	assert.Equal(t, 2, run([]string{"-pending-actions", "bogus"}))
}

func TestQuarantineFlagEnv(t *testing.T) {
	apply := func(args ...string) (eppsim.Config, error) {
		o, err := parseLife(t, rewriteNoneArgs(args)...)
		var cfg eppsim.Config
		if err == nil {
			o.life.apply(&cfg)
		}
		return cfg, err
	}
	cfg, err := apply("--quarantine=960h")
	require.NoError(t, err)
	assert.Equal(t, 960*time.Hour, cfg.Quarantine)
	cfg, err = apply("--quarantine=none")
	require.NoError(t, err)
	assert.Equal(t, store.DurationNone, cfg.Quarantine)
	_, err = apply("--quarantine=-1h")
	require.ErrorContains(t, err, "--quarantine must not be negative")
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	env, err := loadEnvDefaults()
	require.NoError(t, err)
	registerFlags(fs, env)
	require.Error(t, fs.Parse([]string{"--quarantine=garbage"}))

	t.Setenv(envQuarantine, "24h")
	cfg, err = apply()
	require.NoError(t, err)
	assert.Equal(t, 24*time.Hour, cfg.Quarantine)
	cfg, err = apply("--quarantine=1h")
	require.NoError(t, err)
	assert.Equal(t, time.Hour, cfg.Quarantine)
	t.Setenv(envQuarantine, "abc")
	_, err = loadEnvDefaults()
	require.Error(t, err)

	assert.True(t, lifecycleFlagNames["quarantine"])
	t.Setenv(envQuarantine, "24h")
	assert.Equal(t, "env", explicitSources(map[string]bool{})["quarantine"])
	assert.Equal(t, "flag", explicitSources(map[string]bool{"quarantine": true})["quarantine"])
	assert.True(t, explicitSettings(map[string]bool{"quarantine": true}).Quarantine)
}

func TestQuarantineWithRGPExits2(t *testing.T) {
	_, err := eppsim.NewServer(eppsim.Config{Mode: eppsim.ModeStateful, Quarantine: time.Hour, RGP: true})
	require.ErrorIs(t, err, eppsim.ErrQuarantineConflict)
}

func TestPollFormatFlagEnv(t *testing.T) {
	var cfg eppsim.Config
	o, err := parseLife(t, "--poll-format", "profile")
	require.NoError(t, err)
	o.life.apply(&cfg)
	assert.Equal(t, "profile", cfg.PollFormat)

	t.Setenv("EPP_MOCK_POLL_FORMAT", "profile")
	o, err = parseLife(t)
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.life.apply(&cfg)
	assert.Equal(t, "profile", cfg.PollFormat)
	assert.Equal(t, "env", explicitSources(map[string]bool{})["poll-format"])

	t.Setenv("EPP_MOCK_POLL_FORMAT", "")
	assert.Equal(t, 2, run([]string{"-poll-format", "bogus"}))
	t.Setenv("EPP_MOCK_POLL_FORMAT", "bogus")
	assert.Equal(t, 2, run(nil))
}

func TestHostAttrRestoreModeFlagsEnv(t *testing.T) {
	var cfg eppsim.Config
	o, err := parseLife(t, "--host-attr", "--restore-mode", "request")
	require.NoError(t, err)
	o.life.apply(&cfg)
	assert.True(t, cfg.HostAttr)
	assert.Equal(t, "request", cfg.RestoreMode)

	t.Setenv("EPP_MOCK_HOST_ATTR", "true")
	t.Setenv("EPP_MOCK_RESTORE_MODE", "request")
	o, err = parseLife(t)
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.life.apply(&cfg)
	assert.True(t, cfg.HostAttr)
	assert.Equal(t, "request", cfg.RestoreMode)
	assert.Equal(t, "env", explicitSources(map[string]bool{})["restore-mode"])

	assert.Equal(t, 2, run([]string{"-restore-mode", "garbage"}))
	t.Setenv("EPP_MOCK_RESTORE_MODE", "garbage")
	assert.Equal(t, 2, run(nil))
}
