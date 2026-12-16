//go:build unit

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeProfileFile(t *testing.T, y string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "acme.yaml")
	require.NoError(t, os.WriteFile(p, []byte(y), 0o600))
	return p
}

// startUntil starts the binary and returns its stderr lines read until stop matches (or fails on timeout/exit).
func startUntil(t *testing.T, stop string, args ...string) []string {
	t.Helper()
	cmd := exec.Command(builtBinary(t), args...) //nolint:gosec // test-built binary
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
			if strings.Contains(l, stop) {
				return got
			}
		case <-deadline:
			t.Fatalf("timeout waiting for %q; lines: %v", stop, got)
		}
	}
}

func TestProfileFileStartsAndBanner(t *testing.T) {
	f := writeProfileFile(t, "name: acme\ndefaults:\n  rgp: true\npoll_messages:\n  purge: \"Domain {name} purged.\"\n  expiry: \"Domain {name} expired.\"\n")
	got := strings.Join(startUntil(t, "poll templates", "-profile-file", f, "-addr", "127.0.0.1:0"), "\n")
	assert.Contains(t, got, "mock-epp-server: profile=acme (user-defined, not verified; base=generic; file="+f+")")
	assert.Contains(t, got, "mock-epp-server: poll templates: unverified wording (classes: expiry,purge)")
	assert.NotContains(t, got, "purged.")
}

func TestProfileFileEnv(t *testing.T) {
	f := writeProfileFile(t, "name: envprof\n")
	t.Setenv(envProfileFile, f)
	got := strings.Join(startUntil(t, "profile=envprof", "-addr", "127.0.0.1:0"), "\n")
	assert.Contains(t, got, "file="+f)

	// flag wins over env
	f2 := writeProfileFile(t, "name: flagprof\n")
	got = strings.Join(startUntil(t, "profile=flagprof", "-profile-file", f2, "-addr", "127.0.0.1:0"), "\n")
	assert.Contains(t, got, "file="+f2)
}

func TestProfileFileConflicts(t *testing.T) {
	f := writeProfileFile(t, "name: acme\n")
	for _, args := range [][]string{
		{"-profile-file", f, "-profile", "nicat"},
		{"-profile-file", f, "-profile", "generic"},
	} {
		code, stderr := runExit(t, append(args, "-addr", "127.0.0.1:0")...)
		assert.Equal(t, 2, code, args)
		assert.Contains(t, stderr, "--profile-file cannot be combined with --profile")
	}

	t.Setenv(envProfile, "nicat")
	code, stderr := runExit(t, "-profile-file", f, "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "EPP_MOCK_PROFILE")
}

func TestProfileFileStatelessAndBadFile(t *testing.T) {
	f := writeProfileFile(t, "name: acme\n")
	code, stderr := runExit(t, "-profile-file", f, "-mode", "stateless", "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "profile acme requires --mode=stateful")

	code, stderr = runExit(t, "-profile-file", filepath.Join(t.TempDir(), "missing.yaml"), "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "missing.yaml")

	bad := writeProfileFile(t, "name: [unterminated\nsecret-content-xyz\n")
	code, stderr = runExit(t, "-profile-file", bad, "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, bad)
	assert.NotContains(t, stderr, "secret-content-xyz")
}

func TestProfileFileExplicitOverrides(t *testing.T) {
	f := writeProfileFile(t, "name: acme\ndefaults:\n  transfer_lock: 1440h\n  contact_transfer: true\n")
	got := strings.Join(startUntil(t, "contact-transfer=true overridden", "-profile-file", f, "-transfer-lock", "0", "-contact-transfer=false", "-addr", "127.0.0.1:0"), "\n")
	assert.Contains(t, got, "profile=acme: transfer-lock=1440h0m0s overridden by user (--transfer-lock=0s)")

	t.Setenv(envTransferLock, "0")
	got = strings.Join(startUntil(t, "set contact-transfer=true (profile default)", "-profile-file", f, "-addr", "127.0.0.1:0"), "\n")
	assert.Contains(t, got, "profile=acme: transfer-lock=1440h0m0s overridden by user")

	// no explicit settings: defaults applied
	t.Setenv(envTransferLock, "")
	got = strings.Join(startUntil(t, "set contact-transfer=true (profile default)", "-profile-file", f, "-addr", "127.0.0.1:0"), "\n")
	assert.Contains(t, got, "profile=acme: set transfer-lock=1440h0m0s (profile default)")
}

func TestProfileFileGraceNeedsRGPExits1(t *testing.T) {
	f := writeProfileFile(t, "name: acme\ndefaults:\n  grace: true\n")
	code, stderr := runExit(t, "-profile-file", f, "-addr", "127.0.0.1:0")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "profile file")
	assert.Contains(t, stderr, "rgp")
	assert.Contains(t, stderr, f)
}

func TestProfileFileProxyConflict(t *testing.T) {
	f := writeProfileFile(t, "name: acme\n")
	code, stderr := runExit(t, "-upstream", "registry.example:700", "-record", filepath.Join(t.TempDir(), "o.yaml"), "-profile-file", f, "-addr", "127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "--profile-file")
}
