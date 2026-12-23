//go:build unit

package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runCapture runs run(args) and returns the exit code and what it wrote to stderr.
func runCapture(t *testing.T, args ...string) (int, string) {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	code := run(args)
	os.Stderr = old
	require.NoError(t, w.Close())
	out, _ := io.ReadAll(r)
	return code, string(out)
}

func TestLifecycleDefaultsMisuseExitsTwo(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"no-profile", []string{"--mode=stateful", "--lifecycle-defaults"}},
		{"generic", []string{"--mode=stateful", "--profile=generic", "--lifecycle-defaults"}},
		{"stateless", []string{"--mode=stateless", "--lifecycle-defaults"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, msg := runCapture(t, append(tc.args, "--addr=127.0.0.1:0")...)
			assert.Equal(t, 2, code)
			assert.Contains(t, msg, "--lifecycle-defaults")
		})
	}
}

func TestLifecycleDefaultsEnvMisuseExitsTwo(t *testing.T) {
	t.Setenv(envLifecycleDefaults, "true")
	code, msg := runCapture(t, "--mode=stateful", "--addr=127.0.0.1:0")
	assert.Equal(t, 2, code)
	assert.Contains(t, msg, "--lifecycle-defaults")
}

func TestLifecycleDefaultsRGPOffExitsOne(t *testing.T) {
	code := run([]string{"--mode=stateful", "--profile=internetx", "--lifecycle-defaults", "--rgp=false", "--addr=127.0.0.1:0"})
	assert.Equal(t, 1, code)
}

func TestLifecycleDefaultsSourcesLog(t *testing.T) {
	lines := strings.Join(startUntil(t, "max frame payload", "--mode=stateful", "--profile=internetx",
		"--lifecycle-defaults", "--add-grace=2h", "--addr=127.0.0.1:0"), "\n")
	assert.Contains(t, lines, "mock-epp-server: lifecycle: add-grace=2h0m0s (flag)")
	assert.Contains(t, lines, "mock-epp-server: lifecycle: renew-grace=120h0m0s (lifecycle-defaults:internetx)")
	assert.Contains(t, lines, "mock-epp-server: lifecycle: transfer-window=120h0m0s (lifecycle-defaults:internetx)")
	assert.Contains(t, lines, "mock-epp-server: lifecycle: delete-grace=0s (default)")
}

func TestLifecycleDefaultsExplicitZeroAndNone(t *testing.T) {
	lines := strings.Join(startUntil(t, "max frame payload", "--mode=stateful", "--profile=internetx",
		"--lifecycle-defaults", "--add-grace=0", "--renew-grace=none", "--addr=127.0.0.1:0"), "\n")
	assert.Contains(t, lines, "lifecycle: add-grace=0s (flag)")
	assert.Contains(t, lines, "lifecycle: renew-grace=none (flag)")
}

func TestLifecycleDefaultsEnvNoneSource(t *testing.T) {
	t.Setenv(envAddGrace, "none")
	lines := strings.Join(startUntil(t, "max frame payload", "--mode=stateful", "--profile=internetx",
		"--lifecycle-defaults", "--addr=127.0.0.1:0"), "\n")
	assert.Contains(t, lines, "lifecycle: add-grace=none (env)")
}

func TestLifecycleDefaultsEnvSwitch(t *testing.T) {
	t.Setenv(envLifecycleDefaults, "true")
	lines := strings.Join(startUntil(t, "max frame payload", "--mode=stateful", "--profile=nicat", "--addr=127.0.0.1:0"), "\n")
	assert.Contains(t, lines, "lifecycle: ")
	assert.Contains(t, lines, "(lifecycle-defaults:nicat)")
}

func TestLifecycleDefaultsProfileFileBase(t *testing.T) {
	for _, base := range []string{"nicat", "generic"} {
		t.Run(base, func(t *testing.T) {
			f := writeProfileFile(t, "name: acme\nbase: "+base+"\n")
			lines := strings.Join(startUntil(t, "max frame payload", "--mode=stateful", "--profile-file", f,
				"--lifecycle-defaults", "--addr=127.0.0.1:0"), "\n")
			assert.Contains(t, lines, "mock-epp-server: lifecycle: ")
		})
	}
}
