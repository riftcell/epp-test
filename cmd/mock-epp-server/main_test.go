//go:build unit

package main

import (
	"bufio"
	"bytes"
	"crypto/x509"
	"errors"
	"flag"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	simseed "github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/pkg/epp/frame"
)

func TestDefaultListenAddr(t *testing.T) {
	tests := []struct {
		name  string
		set   bool
		value string
		want  string
	}{
		{"unset falls back", false, "", fallbackAddr},
		{"set value used", true, "0.0.0.0:7700", "0.0.0.0:7700"},
		{"empty falls back", true, "", fallbackAddr},
		{"whitespace falls back", true, "   ", fallbackAddr},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv(envAddr, tc.value)
			} else {
				t.Setenv(envAddr, "")
			}
			assert.Equal(t, tc.want, defaultListenAddr(envAddr, fallbackAddr))
		})
	}
}

func TestDefaultListenAddrFlagPrecedence(t *testing.T) {
	t.Setenv(envAddr, "0.0.0.0:7700")
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	addr := fs.String("addr", defaultListenAddr(envAddr, fallbackAddr), "")

	require.NoError(t, fs.Parse(nil))
	assert.Equal(t, "0.0.0.0:7700", *addr)

	fs = flag.NewFlagSet("test", flag.ContinueOnError)
	addr = fs.String("addr", defaultListenAddr(envAddr, fallbackAddr), "")
	require.NoError(t, fs.Parse([]string{"-addr", "1.2.3.4:9"}))
	assert.Equal(t, "1.2.3.4:9", *addr)
}
func TestDefaultMaxFrame(t *testing.T) {
	t.Setenv(envMaxFrame, "")
	v, err := defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame)
	require.NoError(t, err)
	assert.Equal(t, 1048576, v)

	t.Setenv(envMaxFrame, "2048")
	v, err = defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame)
	require.NoError(t, err)
	assert.Equal(t, 2048, v)

	t.Setenv(envMaxFrame, "  ")
	v, err = defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame)
	require.NoError(t, err)
	assert.Equal(t, 1048576, v)

	for _, bad := range []string{"abc", "0", "-5"} {
		t.Setenv(envMaxFrame, bad)
		_, err = defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), envMaxFrame)
	}
}

func TestEnvInt(t *testing.T) {
	const k = "EPP_MOCK_TEST_INT"
	t.Setenv(k, "")
	v, err := envInt(k, 7)
	require.NoError(t, err)
	assert.Equal(t, 7, v)
	t.Setenv(k, "2048")
	v, err = envInt(k, 7)
	require.NoError(t, err)
	assert.Equal(t, 2048, v)
	for _, bad := range []string{"abc", "0", "-5"} {
		t.Setenv(k, bad)
		_, err = envInt(k, 7)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), k)
	}
}

func TestEnvDuration(t *testing.T) {
	const k = "EPP_MOCK_TEST_DUR"
	t.Setenv(k, " ")
	d, err := envDuration(k, time.Minute)
	require.NoError(t, err)
	assert.Equal(t, time.Minute, d)
	t.Setenv(k, "30s")
	d, err = envDuration(k, time.Minute)
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, d)
	t.Setenv(k, "0")
	d, err = envDuration(k, time.Minute)
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), d)
	for _, bad := range []string{"abc", "-1s"} {
		t.Setenv(k, bad)
		_, err = envDuration(k, time.Minute)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), k)
	}
}

func TestLimitFlagPrecedence(t *testing.T) {
	t.Setenv(envMaxSessions, "10")
	def, err := envInt(envMaxSessions, 256)
	require.NoError(t, err)
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	n := fs.Int("max-sessions", def, "")
	require.NoError(t, fs.Parse(nil))
	assert.Equal(t, 10, *n)

	fs = flag.NewFlagSet("test", flag.ContinueOnError)
	n = fs.Int("max-sessions", def, "")
	require.NoError(t, fs.Parse([]string{"-max-sessions", "3"}))
	assert.Equal(t, 3, *n)
}

func TestEnvStringAndBool(t *testing.T) {
	const k = "EPP_MOCK_TEST_STR"
	t.Setenv(k, "")
	assert.Equal(t, "fb", envString(k, "fb"))
	t.Setenv(k, "  stateless ")
	assert.Equal(t, "stateless", envString(k, "fb"))

	t.Setenv(envStrictServices, "")
	b, err := envBool(envStrictServices, true)
	require.NoError(t, err)
	assert.True(t, b)
	for v, want := range map[string]bool{"true": true, "1": true, "false": false} {
		t.Setenv(envStrictServices, v)
		b, err = envBool(envStrictServices, !want)
		require.NoError(t, err)
		assert.Equal(t, want, b)
	}
	t.Setenv(envStrictServices, "yes")
	_, err = envBool(envStrictServices, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), envStrictServices)
	assert.Contains(t, err.Error(), "must be true or false")
}

func TestModeFlagPrecedence(t *testing.T) {
	t.Setenv(envMode, "stateless")
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	mode := fs.String("mode", envString(envMode, "stateful"), "")
	require.NoError(t, fs.Parse(nil))
	assert.Equal(t, "stateless", *mode)

	fs = flag.NewFlagSet("test", flag.ContinueOnError)
	mode = fs.String("mode", envString(envMode, "stateful"), "")
	require.NoError(t, fs.Parse([]string{"-mode", "stateful"}))
	assert.Equal(t, "stateful", *mode)

	fs = flag.NewFlagSet("test", flag.ContinueOnError)
	mode = fs.String("mode", "stateful", "")
	require.NoError(t, fs.Parse([]string{"--mode=stateless"}))
	assert.Equal(t, "stateless", *mode)

	_, err := eppsim.ParseMode("bogus")
	require.Error(t, err)
}

func writeUsers(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "users.yaml")
	body := "users:\n  - id: reg-a\n    password: f\n  - id: reg-b\n    password: g\n"
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

func TestBuildAuthConfig(t *testing.T) {
	cfg, warns, err := buildAuthConfig("any", "", "")
	require.NoError(t, err)
	assert.False(t, cfg.Strict)
	assert.Empty(t, warns)

	cfg, _, err = buildAuthConfig("strict", "", "reg-a:pw-a")
	require.NoError(t, err)
	assert.True(t, cfg.Strict)
	assert.Equal(t, map[string]string{"reg-a": "pw-a"}, cfg.Users)

	cfg, _, err = buildAuthConfig("strict", writeUsers(t), "reg-a:e")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"reg-a": "f", "reg-b": "g"}, cfg.Users)

	_, _, err = buildAuthConfig("strict", "", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--auth-file")
	assert.Contains(t, err.Error(), "EPP_MOCK_AUTH_USERS")

	_, _, err = buildAuthConfig("any", "/some/file", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--auth-file requires --auth strict")

	_, warns, err = buildAuthConfig("any", "", "reg-a:pw-a")
	require.NoError(t, err)
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "EPP_MOCK_AUTH_USERS is ignored unless --auth strict")
	assert.NotContains(t, warns[0], "pw-a")

	_, _, err = buildAuthConfig("bogus", "", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be any or strict")
}

func TestModeBanner(t *testing.T) {
	assert.Equal(t, "mode=stateful (default since v1.3; use --mode=stateless for legacy behaviour)", modeBanner(eppsim.ModeStateful, false))
	assert.Equal(t, "mode=stateful", modeBanner(eppsim.ModeStateful, true))
	assert.Equal(t, "mode=stateless", modeBanner(eppsim.ModeStateless, true))
}

func TestParseClockStart(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 800, time.UTC)
	got, explicit, err := parseClockStart("", now)
	require.NoError(t, err)
	assert.False(t, explicit)
	assert.Equal(t, now.Truncate(time.Second), got)

	want, perr := time.Parse(time.RFC3339, "2026-01-15T10:00:00Z")
	require.NoError(t, perr)
	got, explicit, err = parseClockStart("2026-01-15T10:00:00Z", now)
	require.NoError(t, err)
	assert.True(t, explicit)
	assert.True(t, want.Equal(got))

	got, _, err = parseClockStart("2026-01-15T12:00:00+02:00", now)
	require.NoError(t, err)
	assert.True(t, want.Equal(got))
	assert.Equal(t, time.UTC, got.Location())

	_, _, err = parseClockStart("2026-01-15", now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "EPP_MOCK_CLOCK_START")
	assert.Contains(t, err.Error(), "RFC 3339")
}

func TestParseRandSeed(t *testing.T) {
	seed, explicit, err := parseRandSeed("42")
	require.NoError(t, err)
	assert.True(t, explicit)
	assert.Equal(t, uint64(42), seed)

	_, explicit, err = parseRandSeed("")
	require.NoError(t, err)
	assert.False(t, explicit)

	for _, bad := range []string{"-1", "abc", "18446744073709551616"} {
		_, _, err = parseRandSeed(bad)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "EPP_MOCK_RAND_SEED")
	}
}

func TestStateFlagPrecedence(t *testing.T) {
	t.Setenv(envStateScope, "registrar")
	t.Setenv(envClockStart, "2026-01-15T10:00:00Z")
	t.Setenv(envRandSeed, "7")
	build := func(args ...string) (scope, clock, seed string) {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		sc := fs.String("state-scope", envString(envStateScope, "global"), "")
		cl := fs.String("clock-start", envString(envClockStart, ""), "")
		sd := fs.String("rand-seed", envString(envRandSeed, ""), "")
		require.NoError(t, fs.Parse(args))
		return *sc, *cl, *sd
	}
	sc, cl, sd := build()
	assert.Equal(t, "registrar", sc)
	assert.Equal(t, "2026-01-15T10:00:00Z", cl)
	assert.Equal(t, "7", sd)
	sc, cl, sd = build("-state-scope", "connection", "-clock-start", "2027-01-01T00:00:00Z", "-rand-seed", "9")
	assert.Equal(t, "connection", sc)
	assert.Equal(t, "2027-01-01T00:00:00Z", cl)
	assert.Equal(t, "9", sd)
}

func TestDeleteGraceFlagPrecedence(t *testing.T) {
	build := func(args ...string) time.Duration {
		env, err := envDuration(envDeleteGrace, 0)
		require.NoError(t, err)
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		g := fs.Duration("delete-grace", env, "")
		require.NoError(t, fs.Parse(args))
		return *g
	}
	assert.Equal(t, time.Duration(0), build())
	t.Setenv(envDeleteGrace, "24h")
	assert.Equal(t, 24*time.Hour, build())
	assert.Equal(t, time.Hour, build("-delete-grace", "1h"))
}

func TestDeleteGraceEnvInvalid(t *testing.T) {
	for _, bad := range []string{"-5m", "soon"} {
		t.Setenv(envDeleteGrace, bad)
		_, err := envDuration(envDeleteGrace, 0)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "EPP_MOCK_DELETE_GRACE")
	}
}

func TestTransferWindowFlagPrecedence(t *testing.T) {
	build := func(args ...string) time.Duration {
		env, err := envDuration(envTransferWindow, eppsim.DefaultTransferWindow)
		require.NoError(t, err)
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		w := fs.Duration("transfer-window", env, "")
		require.NoError(t, fs.Parse(args))
		return *w
	}
	assert.Equal(t, 15*time.Second, build())
	t.Setenv(envTransferWindow, "1m")
	assert.Equal(t, time.Minute, build())
	assert.Equal(t, time.Duration(0), build("-transfer-window", "0"))
}

func TestTransferWindowEnvInvalid(t *testing.T) {
	for _, bad := range []string{"-5s", "soon"} {
		t.Setenv(envTransferWindow, bad)
		_, err := envDuration(envTransferWindow, eppsim.DefaultTransferWindow)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "EPP_MOCK_TRANSFER_WINDOW")
	}
}

func TestClockFlagPrecedence(t *testing.T) {
	build := func(args ...string) string {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		c := fs.String("clock", envString(envClock, string(eppsim.ClockFrozen)), "")
		require.NoError(t, fs.Parse(args))
		return *c
	}
	assert.Equal(t, "frozen", build())
	t.Setenv(envClock, "running")
	assert.Equal(t, "running", build())
	assert.Equal(t, "frozen", build("-clock", "frozen"))
	_, err := eppsim.ParseClockMode("fast")
	require.Error(t, err)
}

func TestPollPiggybackFlagPrecedence(t *testing.T) {
	build := func(args ...string) bool {
		env, err := envBool(envPollPiggyback, false)
		require.NoError(t, err)
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		p := fs.Bool("poll-piggyback", env, "")
		require.NoError(t, fs.Parse(args))
		return *p
	}
	assert.False(t, build())
	t.Setenv(envPollPiggyback, "true")
	assert.True(t, build())
	assert.False(t, build("-poll-piggyback=false"))
	t.Setenv(envPollPiggyback, "maybe")
	_, err := envBool(envPollPiggyback, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "EPP_MOCK_POLL_PIGGYBACK")
}

func TestSeedFlagPrecedence(t *testing.T) {
	build := func(args ...string) string {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		v := fs.String("seed", envString(envSeed, ""), "")
		require.NoError(t, fs.Parse(args))
		return *v
	}
	assert.Equal(t, "", build())
	t.Setenv(envSeed, "/env.yaml")
	assert.Equal(t, "/env.yaml", build())
	assert.Equal(t, "/flag.yaml", build("-seed", "/flag.yaml"))
}

func TestAdminFlagsPrecedence(t *testing.T) {
	build := func(args ...string) (string, string) {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		a := fs.String("admin-addr", envString(envAdminAddr, ""), "")
		tk := fs.String("admin-token", envString(envAdminToken, ""), "")
		require.NoError(t, fs.Parse(args))
		return *a, *tk
	}
	a, tk := build()
	assert.Equal(t, "", a)
	assert.Equal(t, "", tk)
	t.Setenv(envAdminAddr, "127.0.0.1:1")
	t.Setenv(envAdminToken, "envtok")
	a, tk = build()
	assert.Equal(t, "127.0.0.1:1", a)
	assert.Equal(t, "envtok", tk)
	a, tk = build("-admin-addr", "127.0.0.1:2", "-admin-token", "flagtok")
	assert.Equal(t, "127.0.0.1:2", a)
	assert.Equal(t, "flagtok", tk)
}

func TestSeedExampleLoads(t *testing.T) {
	sd, err := simseed.LoadFile("testdata/seed-example.yaml")
	require.NoError(t, err)
	_, err = eppsim.NewServer(eppsim.Config{Seed: sd})
	require.NoError(t, err)
}

func TestRGPFlagPrecedence(t *testing.T) {
	type vals struct {
		on          bool
		red, pd, pr time.Duration
	}
	build := func(args ...string) vals {
		on, err := envBool(envRGP, false)
		require.NoError(t, err)
		red, err := envDuration(envRGPRedemption, eppsim.DefaultRGPRedemption)
		require.NoError(t, err)
		pd, err := envDuration(envRGPPendingDelete, eppsim.DefaultRGPPendingDelete)
		require.NoError(t, err)
		pr, err := envDuration(envRGPPendingRestore, eppsim.DefaultRGPPendingRestore)
		require.NoError(t, err)
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fon := fs.Bool("rgp", on, "")
		fred := fs.Duration("rgp-redemption", red, "")
		fpd := fs.Duration("rgp-pending-delete", pd, "")
		fpr := fs.Duration("rgp-pending-restore", pr, "")
		require.NoError(t, fs.Parse(args))
		return vals{*fon, *fred, *fpd, *fpr}
	}
	assert.Equal(t, vals{false, 720 * time.Hour, 120 * time.Hour, 168 * time.Hour}, build())
	t.Setenv(envRGP, "true")
	t.Setenv(envRGPRedemption, "48h")
	t.Setenv(envRGPPendingDelete, "24h")
	t.Setenv(envRGPPendingRestore, "12h")
	assert.Equal(t, vals{true, 48 * time.Hour, 24 * time.Hour, 12 * time.Hour}, build())
	assert.Equal(t, vals{false, time.Hour, 24 * time.Hour, 12 * time.Hour}, build("-rgp=false", "-rgp-redemption", "1h"))
}

func TestRGPPeriodEnvInvalid(t *testing.T) {
	for _, k := range []string{envRGPRedemption, envRGPPendingDelete, envRGPPendingRestore} {
		t.Setenv(k, "soon")
		_, err := envDuration(k, time.Hour)
		require.Error(t, err, k)
		assert.Contains(t, err.Error(), k)
		t.Setenv(k, "")
	}
}

func TestMaxDSRecordsFlagPrecedence(t *testing.T) {
	build := func(args ...string) int {
		env, err := envInt(envMaxDSRecords, eppsim.DefaultLimits().MaxDSRecords)
		require.NoError(t, err)
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		n := fs.Int("max-ds-records", env, "")
		require.NoError(t, fs.Parse(args))
		return *n
	}
	assert.Equal(t, 8, build())
	t.Setenv(envMaxDSRecords, "3")
	assert.Equal(t, 3, build())
	assert.Equal(t, 5, build("-max-ds-records", "5"))
	t.Setenv(envMaxDSRecords, "0")
	_, err := envInt(envMaxDSRecords, 8)
	require.Error(t, err)
}

func TestFixturesFlagPrecedence(t *testing.T) {
	build := func(args ...string) string {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		v := fs.String("fixtures", envString(envFixtures, ""), "")
		require.NoError(t, fs.Parse(args))
		return *v
	}
	assert.Equal(t, "", build())
	t.Setenv(envFixtures, "/env.yaml")
	assert.Equal(t, "/env.yaml", build())
	assert.Equal(t, "/flag.yaml", build("-fixtures", "/flag.yaml"))
}

func TestFixturesExampleLoads(t *testing.T) {
	set, warns, err := fixture.LoadFile("testdata/fixtures-example.yaml")
	require.NoError(t, err)
	assert.Empty(t, warns)
	_, err = eppsim.NewServer(eppsim.Config{Fixtures: set})
	require.NoError(t, err)
	_, err = eppsim.NewServer(eppsim.Config{Fixtures: set, Mode: eppsim.ModeStateless})
	require.ErrorIs(t, err, eppsim.ErrFixtureEffectStateless)
}

func TestInternetXFeeFixtureExampleLoads(t *testing.T) {
	set, warns, err := fixture.LoadFile("../../docs/examples/fixtures-internetx-fee.yaml")
	require.NoError(t, err)
	assert.Empty(t, warns)
	_, err = eppsim.NewServer(eppsim.Config{Fixtures: set, RegistryProfile: "internetx"})
	require.NoError(t, err)
}

func TestFixturesLintIgnoresServerEnv(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "mock-epp-server")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput() //nolint:gosec // fixed arguments
	require.NoError(t, err, string(out))
	bad := filepath.Join(dir, "bad.yaml")
	require.NoError(t, os.WriteFile(bad, []byte("version: 1\nfixtures:\n  - name: a\n    bogus: 1\n"), 0o600))

	cmd := exec.Command(bin, "fixtures", "lint", bad) //nolint:gosec // test-built binary
	cmd.Env = append(os.Environ(), "EPP_MOCK_MAX_FRAME=garbage")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	var ee *exec.ExitError
	require.True(t, errors.As(err, &ee), "expected exit error, got %v", err)
	assert.Equal(t, 1, ee.ExitCode())
	assert.Contains(t, stderr.String(), "error: ")
}

func TestProfileFlagPrecedence(t *testing.T) {
	build := func(args ...string) string {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		v := fs.String("profile", envString(envProfile, "generic"), "")
		require.NoError(t, fs.Parse(args))
		return *v
	}
	assert.Equal(t, "generic", build())
	t.Setenv(envProfile, "nicat")
	assert.Equal(t, "nicat", build())
	assert.Equal(t, "eurid", build("-profile", "eurid"))
}

func TestProfileBanner(t *testing.T) {
	assert.Equal(t, "profile=generic (RFC baseline)", profileBanner(profile.Info{Name: "generic"}))
	assert.Equal(t, "profile=nicat (documentation-based, not OT&E-verified; 0 guess rules active)",
		profileBanner(profile.Info{Name: "nicat", Provenance: profile.Provenance}))
	got := profileBanner(profile.Info{Name: "eurid", Provenance: profile.Provenance, GuessRules: 3})
	assert.True(t, strings.HasSuffix(got, "; 3 guess rules active)"), got)
}

func TestTransferWindowExplicit(t *testing.T) {
	mk := func(args ...string) map[string]bool {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.Duration("transfer-window", 0, "")
		require.NoError(t, fs.Parse(args))
		return explicitFlags(fs)
	}
	assert.False(t, transferWindowExplicit(mk()))
	assert.True(t, transferWindowExplicit(mk("-transfer-window", "1m")))
	t.Setenv(envTransferWindow, "1m")
	assert.True(t, transferWindowExplicit(mk()))
}

var (
	binOnce     sync.Once
	binPath     string
	errBuildBin error
)

func builtBinary(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the binary")
	}
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "mock-epp-bin")
		if err != nil {
			errBuildBin = err
			return
		}
		binPath = filepath.Join(dir, "mock-epp-server")
		if out, err := exec.Command("go", "build", "-o", binPath, ".").CombinedOutput(); err != nil { //nolint:gosec // fixed arguments
			errBuildBin = errors.New(string(out))
		}
	})
	require.NoError(t, errBuildBin)
	return binPath
}

func runExit(t *testing.T, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(builtBinary(t), args...) //nolint:gosec // test-built binary
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	require.True(t, errors.As(err, &ee), "expected exit error, got %v", err)
	return ee.ExitCode(), stderr.String()
}

func TestProfileStatelessExits2(t *testing.T) {
	code, stderr := runExit(t, "-profile", "nicat", "-mode", "stateless", "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "mock-epp-server: profile nicat requires --mode=stateful")
}

func TestProfileUnknownExits2(t *testing.T) {
	code, stderr := runExit(t, "-profile", "foo", "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, `unknown profile "foo"`)
}

func TestProfileStartupOrder(t *testing.T) {
	cmd := exec.Command(builtBinary(t), "-profile", "nicat", "-addr", "127.0.0.1:0") //nolint:gosec // test-built binary
	pipe, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(pipe)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	deadline := time.After(10 * time.Second)
	var got []string
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatalf("stderr closed early: %v", got)
			}
			got = append(got, l)
			if strings.Contains(l, "profile=nicat: set transfer=immediate (profile default)") {
				require.Contains(t, got[0], "mock-epp-server listening on")
				all := strings.Join(got, "\n")
				assert.Contains(t, all, "profile=nicat (documentation-based, not OT&E-verified")
				return
			}
		case <-deadline:
			t.Fatalf("timeout; lines: %v", got)
		}
	}
}

func TestProfileHelp(t *testing.T) {
	cmd := exec.Command(builtBinary(t), "-h") //nolint:gosec // test-built binary
	out, _ := cmd.CombinedOutput()
	h := string(out)
	assert.Contains(t, h, "-profile")
	assert.Contains(t, h, "documentation-based, not OT&E-verified")
	assert.Contains(t, h, "-fault-profile")
	assert.Contains(t, h, "not the same as -fault-profile")
}

func TestWantsVersion(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"--version"}, true},
		{[]string{"-version"}, true},
		{[]string{"--version=true"}, true},
		{[]string{"-version=true"}, true},
		{[]string{"-addr", "x", "--version"}, true},
		{[]string{"--version=false"}, false},
		{[]string{}, false},
		{[]string{"-addr", "127.0.0.1:0"}, false},
		{[]string{"--", "--version"}, false},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, wantsVersion(c.args), "%v", c.args)
	}
}

func TestVersionFlag(t *testing.T) {
	cmd := exec.Command(builtBinary(t), "--version") //nolint:gosec // test-built binary
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Run())
	assert.Equal(t, "mock-epp-server dev\n", stdout.String())
	assert.Empty(t, stderr.String())
}

func TestVersionFlagLdflags(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	path := filepath.Join(t.TempDir(), "mock-epp-server")
	out, err := exec.Command("go", "build", "-ldflags", "-X main.version=1.2.3-test", "-o", path, ".").CombinedOutput() //nolint:gosec // fixed arguments
	require.NoError(t, err, string(out))
	got, err := exec.Command(path, "--version").Output() //nolint:gosec // test-built binary
	require.NoError(t, err)
	assert.Equal(t, "mock-epp-server 1.2.3-test\n", string(got))
}

func TestStartupVersionLine(t *testing.T) {
	cmd := exec.Command(builtBinary(t), "-addr", "127.0.0.1:0") //nolint:gosec // test-built binary
	pipe, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(pipe)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	deadline := time.After(10 * time.Second)
	var got []string
	for len(got) < 3 {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatalf("stderr closed early: %v", got)
			}
			got = append(got, l)
		case <-deadline:
			t.Fatalf("timeout; lines: %v", got)
		}
	}
	assert.Contains(t, got[0], "mock-epp-server listening on")
	assert.Contains(t, got[1], "mock-epp-server: mode=stateful")
	assert.True(t, strings.HasSuffix(got[2], "mock-epp-server: version=dev"), got[2])
}

func occupiedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

func TestAdminBindFailureLeavesNoRecording(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec.yaml")
	code, stderr := runExit(t, "-addr", "127.0.0.1:0", "-admin-addr", occupiedAddr(t), "-record", rec)
	assert.NotZero(t, code, stderr)
	assert.NoFileExists(t, rec)
}

func TestEPPBindFailureLeavesNoRecording(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec.yaml")
	code, stderr := runExit(t, "-addr", occupiedAddr(t), "-record", rec)
	assert.NotZero(t, code, stderr)
	assert.NoFileExists(t, rec)
}

func TestRecordHappyPathCreatesFile(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "rec.yaml")
	cmd := exec.Command(builtBinary(t), "-addr", "127.0.0.1:0", "-admin-addr", "localhost:0", "-record", rec) //nolint:gosec // test-built binary
	pipe, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan string, 128)
	go func() {
		sc := bufio.NewScanner(pipe)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	deadline := time.After(10 * time.Second)
	for ready := false; !ready; {
		select {
		case l, ok := <-lines:
			require.True(t, ok, "stderr closed early")
			ready = strings.Contains(l, "admin listening on")
		case <-deadline:
			t.Fatal("timeout waiting for admin listening line")
		}
	}
	assert.FileExists(t, rec)
	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	go func() {
		for range lines { //nolint:revive // drain so the child never blocks on stderr
		}
	}()
	require.NoError(t, cmd.Wait())
	assert.FileExists(t, rec)
}

func TestProxyRejectsStateScopeFlag(t *testing.T) {
	code, stderr := runExit(t, "-upstream", "epp.example.test:700", "-record", filepath.Join(t.TempDir(), "r.yaml"), "-state-scope", "registrar")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "--state-scope")
}

func TestProxyRejectsMultipleSimFlags(t *testing.T) {
	code, stderr := runExit(t, "-upstream", "epp.example.test:700", "-record", filepath.Join(t.TempDir(), "r.yaml"),
		"-clock", "running", "-admin-token", "x", "-mode", "stateful")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "--clock")
	assert.Contains(t, stderr, "--admin-token")
	assert.Contains(t, stderr, "--mode stateful")
}

func TestProxyEnvOnlyWarns(t *testing.T) {
	env := map[string]string{"EPP_MOCK_STATE_SCOPE": "registrar"}
	w := proxyEnvWarnings(func(k string) string { return env[k] }, map[string]bool{})
	require.Len(t, w, 1)
	assert.Contains(t, w[0], "EPP_MOCK_STATE_SCOPE")
}

func sanOptions(t *testing.T, args []string) *options {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	o := registerFlags(fs, envDefaults{})
	require.NoError(t, fs.Parse(args))
	return o
}

func TestSANFromEnv(t *testing.T) {
	t.Setenv(envSAN, "mock-epp,10.0.0.5")
	o := sanOptions(t, nil)
	require.Equal(t, "mock-epp,10.0.0.5", *o.san)

	cert, err := genSelfSignedCert(splitSANs(*o.san))
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	assert.Contains(t, leaf.DNSNames, "mock-epp")
	assert.Contains(t, leaf.DNSNames, "localhost")
	var ips []string
	for _, ip := range leaf.IPAddresses {
		ips = append(ips, ip.String())
	}
	assert.Contains(t, ips, "10.0.0.5")
}

func TestSANFlagOverridesEnv(t *testing.T) {
	t.Setenv(envSAN, "mock-epp,10.0.0.5")
	o := sanOptions(t, []string{"-san", "other.test"})
	assert.Equal(t, "other.test", *o.san)
	assert.Equal(t, []string{"a", "b"}, splitSANs("a, ,b"))
}
