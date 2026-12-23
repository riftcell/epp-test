//go:build unit

package main

import (
	"flag"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestNoneLiteralMatchesSentinel(t *testing.T) {
	d, err := time.ParseDuration(noneLiteral)
	require.NoError(t, err)
	assert.Equal(t, store.DurationNone, d)
}

func TestRewriteNoneArgs(t *testing.T) {
	cases := []struct {
		name     string
		in, want []string
	}{
		{"equals form", []string{"--add-grace=none"}, []string{"--add-grace=" + noneLiteral}},
		{"single dash equals", []string{"-add-grace=none"}, []string{"-add-grace=" + noneLiteral}},
		{"space form", []string{"-add-grace", "none"}, []string{"-add-grace", noneLiteral}},
		{"case insensitive", []string{"--delete-grace", "NONE"}, []string{"--delete-grace", noneLiteral}},
		{"stops at double dash", []string{"--", "--add-grace=none"}, []string{"--", "--add-grace=none"}},
		{"non-listed flag untouched", []string{"--exdate-mode", "none", "--profile=none"}, []string{"--exdate-mode", "none", "--profile=none"}},
		{"explicit zero untouched", []string{"--add-grace", "0"}, []string{"--add-grace", "0"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := append([]string(nil), c.in...)
			assert.Equal(t, c.want, rewriteNoneArgs(in))
			assert.Equal(t, c.in, in, "input must not be mutated")
		})
	}
}

func TestNoneEnv(t *testing.T) {
	keys := map[string]func(*lifecycleEnv) time.Duration{
		envAddGrace:       func(e *lifecycleEnv) time.Duration { return e.addGrace },
		envRenewGrace:     func(e *lifecycleEnv) time.Duration { return e.renewGrace },
		envAutoRenewGrace: func(e *lifecycleEnv) time.Duration { return e.autoRenewGrace },
		envTransferGrace:  func(e *lifecycleEnv) time.Duration { return e.transferGrace },
		envTransferLock:   func(e *lifecycleEnv) time.Duration { return e.transferLock },
	}
	for k, get := range keys {
		t.Run("env none "+k, func(t *testing.T) {
			t.Setenv(k, "none")
			e, err := loadLifecycleEnv()
			require.NoError(t, err)
			assert.Equal(t, store.DurationNone, get(&e))
			assert.True(t, settingExplicit(nil, "x", k))
		})
		t.Run("env 0 explicit "+k, func(t *testing.T) {
			t.Setenv(k, "0")
			e, err := loadLifecycleEnv()
			require.NoError(t, err)
			assert.Zero(t, get(&e))
			assert.True(t, settingExplicit(nil, "x", k))
		})
		t.Run("env negative error "+k, func(t *testing.T) {
			t.Setenv(k, "-5s")
			_, err := loadLifecycleEnv()
			require.ErrorContains(t, err, "invalid "+k)
		})
	}
	for _, k := range []string{envDeleteGrace, envRGPRedemption, envRGPPendingDelete, envRGPPendingRestore} {
		t.Run("main env none "+k, func(t *testing.T) {
			t.Setenv(k, "none")
			e, err := loadEnvDefaults()
			require.NoError(t, err)
			assert.Contains(t, []time.Duration{e.grace, e.rgpRed, e.rgpPD, e.rgpPR}, store.DurationNone)
		})
		t.Run("main env negative "+k, func(t *testing.T) {
			t.Setenv(k, "-5s")
			_, err := loadEnvDefaults()
			require.ErrorContains(t, err, "invalid "+k)
		})
	}
}

func TestNoneFlagsParseAndValidate(t *testing.T) {
	for _, name := range []string{"add-grace", "renew-grace", "autorenew-grace", "transfer-grace", "transfer-lock"} {
		t.Run(name, func(t *testing.T) {
			o, err := parseLife(t, rewriteNoneArgs([]string{"--" + name, "none"})...)
			require.NoError(t, err)
			assert.NotNil(t, o)
		})
	}
	_, err := parseLife(t, "--add-grace=-5s")
	require.ErrorContains(t, err, "--add-grace must not be negative")

	// explicit 0 and none are both visible to explicitFlags
	env, err := loadEnvDefaults()
	require.NoError(t, err)
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	o := registerFlags(fs, env)
	require.NoError(t, fs.Parse(rewriteNoneArgs([]string{"--add-grace=0", "--renew-grace", "none", "--delete-grace=none", "--rgp-redemption=none"})))
	given := explicitFlags(fs)
	assert.True(t, given["add-grace"])
	assert.True(t, given["renew-grace"])
	assert.Zero(t, *o.life.addGrace)
	assert.Equal(t, store.DurationNone, *o.life.renewGrace)
	assert.Equal(t, store.DurationNone, *o.deleteGrace)
	assert.Equal(t, store.DurationNone, *o.rgpRedemption)
}

func TestRunNegativeStillExitsOne(t *testing.T) {
	assert.Equal(t, 1, run([]string{"--delete-grace=-5s"}))
	assert.Equal(t, 1, run([]string{"--rgp-redemption=-5s"}))
	assert.Equal(t, 1, run([]string{"--add-grace=-5s"}))
}
