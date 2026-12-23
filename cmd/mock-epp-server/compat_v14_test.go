//go:build unit

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

// v1.4.0 truth; phase 27 (FAULT-03..08) may only extend, never change, these
// results, and may do so only through a documented exception: the guard
// scripts/check-golden-v14.sh will fail otherwise. The fixture YAML is a
// golden input and is guarded as well.

var updateEPPCLICompat = flag.Bool("update-epp-cli-compat", false, "regenerate v1.4.0 CLI compat goldens (run once against v1.4.0 code)")

const compatFixture = "testdata/compat/v1.4.0-legacy-fault.yaml"

func checkCLIGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "compat", name)
	if *updateEPPCLICompat {
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644)) //nolint:gosec // test fixture
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
	require.NoError(t, err)
	require.Equal(t, string(want), got)
}

// loadViaFlags drives the production flag registration and fault profile
// loader exactly as run does, without starting a server.
func loadViaFlags(args []string) (string, error) {
	fs := flag.NewFlagSet("mock-epp-server", flag.ContinueOnError)
	fs.SetOutput(&strings.Builder{})
	o := registerFlags(fs, envDefaults{})
	if err := fs.Parse(args); err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	p, err := loadFaultProfile(explicitFlags(fs), *o.faultProfile,
		*o.connectDelay, *o.loginMode, *o.loginFailCount,
		*o.responseDelay, *o.disconnectAfter,
		*o.malformedFrame, *o.faultMismatch, *o.faultProfileYAML, *o.splitWrites)
	if err != nil {
		return "", err
	}
	return dumpProfile(p), nil
}

// dumpProfile prints exactly the v1.4.0 fields, so later additive fields do not change the golden.
func dumpProfile(p fault.FaultProfile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "connect_delay=%q response_delay=%q login_mode=%q login_fail_count=%d disconnect_at=%q disconnect_after=%d malformed_frame=%q fault_mismatch=%q",
		p.ConnectDelay, p.ResponseDelay, p.LoginMode, p.LoginFailCount, p.DisconnectAt, p.DisconnectAfter, p.MalformedFrame, p.FaultMismatch)
	for i, r := range p.PerOp {
		fmt.Fprintf(&b, "\n  per_op[%d] match=%q delay=%q result_code=%d mismatch=%t disconnect=%t", i, r.Match, r.Delay, r.ResultCode, r.Mismatch, r.Disconnect)
	}
	return b.String()
}

func TestCLICompatV14_LegacyFaultProfile(t *testing.T) {
	got, err := loadViaFlags([]string{"-fault-profile", compatFixture})
	require.NoError(t, err)
	checkCLIGolden(t, "v1.4.0-legacy-fault-profile.golden", got+"\n")
}

func TestCLICompatV14_FlagPrecedence(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"yaml-only", []string{"-fault-profile", compatFixture}},
		{"flags-only", []string{"-login-mode", "always", "-response-delay", "5ms", "-disconnect-after", "3"}},
		{"override-login-mode", []string{"-fault-profile", compatFixture, "-login-mode", "hang"}},
		{"override-response-delay", []string{"-fault-profile", compatFixture, "-response-delay", "1s"}},
		{"override-disconnect-after", []string{"-fault-profile", compatFixture, "-disconnect-after", "1"}},
		{"override-connect-delay", []string{"-fault-profile", compatFixture, "-connect-delay", "2s"}},
		{"override-login-fail-count", []string{"-fault-profile", compatFixture, "-login-fail-count", "9"}},
		{"malformed-length_overflow", []string{"-fault-profile", compatFixture, "-malformed-frame", "length_overflow"}},
		{"malformed-invalid_xml", []string{"-malformed-frame", "invalid_xml"}},
		{"malformed-garbage", []string{"-malformed-frame", "garbage"}},
		{"fault-mismatch", []string{"-fault-profile", compatFixture, "-fault-mismatch", "host:create"}},
		{"explicit-zero-disconnect-after", []string{"-fault-profile", compatFixture, "-disconnect-after", "0"}},
		{"explicit-empty-login-mode", []string{"-fault-profile", compatFixture, "-login-mode", ""}},
	}
	var b strings.Builder
	for _, tc := range cases {
		got, err := loadViaFlags(tc.args)
		if err != nil {
			got = "ERROR: " + err.Error()
		}
		fmt.Fprintf(&b, "== %s %q\n%s\n", tc.name, tc.args, got)
	}
	checkCLIGolden(t, "v1.4.0-flag-precedence.golden", b.String())
}

func TestCLICompatV14_FaultErrors(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		return p
	}
	cases := []struct {
		name string
		path string
	}{
		{"bad-connect-delay", write("a.yaml", "connect_delay: soon\n")},
		{"bad-response-delay", write("b.yaml", "response_delay: 5x\n")},
		{"bad-per-op-delay", write("c.yaml", "per_op:\n  - match: poll\n    delay: later\n")},
		{"bad-yaml", write("d.yaml", "connect_delay: [unterminated\n")},
		{"wrong-type", write("e.yaml", "disconnect_after: many\n")},
		{"unknown-key", write("f.yaml", "no_such_key: 1\nlogin_mode: always\n")},
		{"missing-file", filepath.Join(dir, "missing.yaml")},
	}
	var b strings.Builder
	for _, tc := range cases {
		got, err := loadViaFlags([]string{"-fault-profile", tc.path})
		if err != nil {
			got = "ERROR: " + strings.ReplaceAll(err.Error(), dir, "<dir>")
		}
		fmt.Fprintf(&b, "== %s\n%s\n", tc.name, got)
	}
	// Flag-level override of an invalid value, and a parse error.
	for _, args := range [][]string{{"-response-delay", "bogus"}, {"-disconnect-after", "x"}, {"-no-such-flag"}} {
		got, err := loadViaFlags(args)
		if err != nil {
			got = "ERROR: " + err.Error()
		}
		fmt.Fprintf(&b, "== args %q\n%s\n", args, got)
	}
	checkCLIGolden(t, "v1.4.0-fault-errors.golden", b.String())
}

// loadFaultProfileFromArgs drives registerFlags and loadFaultProfile like run does.
func loadFaultProfileFromArgs(t *testing.T, args []string) (fault.FaultProfile, error) {
	t.Helper()
	fs := flag.NewFlagSet("mock-epp-server", flag.ContinueOnError)
	fs.SetOutput(&strings.Builder{})
	o := registerFlags(fs, envDefaults{})
	require.NoError(t, fs.Parse(args))
	return loadFaultProfile(explicitFlags(fs), *o.faultProfile,
		*o.connectDelay, *o.loginMode, *o.loginFailCount,
		*o.responseDelay, *o.disconnectAfter,
		*o.malformedFrame, *o.faultMismatch, *o.faultProfileYAML, *o.splitWrites)
}

// TestCLICompatV14_NoLifecycleLinesWithoutSwitch pins the startup log without --lifecycle-defaults: no
// lifecycle: line and the v1.4 delete-grace, rgp and grace lines unchanged.
func TestCLICompatV14_NoLifecycleLinesWithoutSwitch(t *testing.T) {
	for _, p := range []string{"nicat", "internetx", "eurid"} {
		t.Run(p, func(t *testing.T) {
			lines := startUntil(t, "max frame payload", "--mode=stateful", "--profile="+p, "--addr=127.0.0.1:0")
			joined := strings.Join(lines, "\n")
			assert.NotContains(t, joined, "mock-epp-server: lifecycle:")
			assert.Contains(t, joined, "mock-epp-server: delete-grace=0s (immediate delete)")
			assert.Contains(t, joined, "mock-epp-server: rgp=false (redemption=")
			assert.Contains(t, joined, `mock-epp-server: grace=false (add=0s renew=0s autorenew=0s transfer=0s) exdate-mode="" transfer-lock=0s contact-transfer=false poll-events=""`)
		})
	}
}
