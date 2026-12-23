//go:build unit

package main

import (
	"bufio"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/rri"
)

func TestParseUsers(t *testing.T) {
	m, err := parseUsers([]string{"DENIC-1:5EBE2294ECD0E0F08EAB7690D2A6EE69"})
	require.NoError(t, err)
	assert.Equal(t, "5ebe2294ecd0e0f08eab7690d2a6ee69", m["DENIC-1"])
	for _, bad := range []string{"nocolon", "id:short", ":5ebe2294ecd0e0f08eab7690d2a6ee69", "id:zzbe2294ecd0e0f08eab7690d2a6ee69"} {
		_, err := parseUsers([]string{bad})
		assert.Error(t, err, bad)
	}
	m, err = parseUsers(nil)
	require.NoError(t, err)
	assert.Nil(t, m)
}

func TestParseCSV(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, parseCSV(" a, ,b,"))
	assert.Nil(t, parseCSV(""))
}

func TestParseStatefulClock(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 999, time.UTC) }
	s, running, err := parseStatefulClock("", "", now)
	require.NoError(t, err)
	assert.False(t, running)
	assert.Equal(t, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), s)
	s, running, err = parseStatefulClock("2026-01-15T10:00:00Z", "running", now)
	require.NoError(t, err)
	assert.True(t, running)
	assert.Equal(t, 15, s.Day())
	_, _, err = parseStatefulClock("yesterday", "frozen", now)
	assert.Error(t, err)
	_, _, err = parseStatefulClock("", "fast", now)
	assert.Error(t, err)
}

func TestResolveSeedYAML(t *testing.T) {
	b, err := resolveSeedYAML("", "a: 1")
	require.NoError(t, err)
	assert.Equal(t, "a: 1", string(b))
	b, err = resolveSeedYAML("", "YTogMQ==")
	require.NoError(t, err)
	assert.Equal(t, "a: 1", string(b))
	_, err = resolveSeedYAML("x.yaml", "a: 1")
	assert.Error(t, err)
	_, err = resolveSeedYAML("/nonexistent/seed.yaml", "")
	assert.Error(t, err)
	b, err = resolveSeedYAML("", "")
	require.NoError(t, err)
	assert.Nil(t, b)
}

func TestParseLifecycle(t *testing.T) {
	d, err := parseLifecycle("x", "24h")
	require.NoError(t, err)
	assert.Equal(t, 24*time.Hour, d)
	for _, bad := range []string{"abc", "-1h"} {
		_, err := parseLifecycle("x", bad)
		assert.Error(t, err, bad)
	}
}

func exitCode(t *testing.T, bin string, env []string, args ...string) int {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	err := cmd.Run()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	require.True(t, errors.As(err, &ee), err)
	return ee.ExitCode()
}

func TestInvalidNewInputsExit2(t *testing.T) {
	bin := buildRRIBinary(t)
	addr := freeAddr(t)
	cases := map[string][]string{
		"mode":        {"--mode=bogus"},
		"preset":      {"--mode=stateful", "--profile=bogus"},
		"user":        {"--mode=stateful", "--user=bad"},
		"duration":    {"--mode=stateful", "--rgp-redemption=-5h"},
		"clock":       {"--mode=stateful", "--clock=warp"},
		"clock-start": {"--mode=stateful", "--clock-start=nope"},
		"admin-bind":  {"--mode=stateful", "--admin-addr=0.0.0.0:0"},
		"admin-same":  {"--mode=stateful", "--admin-addr=" + addr},
		"seed-both":   {"--mode=stateful", "--seed-file=x.yaml", "--seed-yaml=a: 1"},
		"seed-bad":    {"--mode=stateful", "--seed-yaml=not: [valid"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, 2, exitCode(t, bin, nil, append([]string{"-addr", addr}, args...)...))
		})
	}
}

// startBinary runs the binary and returns its address, the first n stderr lines and a stop func.
func startBinary(t *testing.T, bin string, env []string, n int, args ...string) (string, []string) {
	t.Helper()
	addr := freeAddr(t)
	cmd := exec.Command(bin, append([]string{"-addr", addr, "-rand-seed", "1"}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	stderr, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	sc := bufio.NewScanner(stderr)
	var lines []string
	for len(lines) < n && sc.Scan() {
		lines = append(lines, logTimestampRe.ReplaceAllString(sc.Text(), ""))
	}
	go func() {
		for sc.Scan() {
		}
	}()
	return addr, lines
}

func checkFree(t *testing.T, addr string) {
	t.Helper()
	var conn net.Conn
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		conn = c
		return true
	}, 5*time.Second, 20*time.Millisecond)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	for _, f := range []string{
		"version: 5.0\naction: LOGIN\nuser: DENIC-1\npassword: x\n",
		"version: 5.0\naction: CHECK\nobject: domain\ndomain: free-name-1.de\n",
	} {
		require.NoError(t, rri.WriteRRIFrame(conn, []byte(f)))
	}
	r1, err := rri.ReadRRIFrame(conn)
	require.NoError(t, err)
	require.Contains(t, string(r1), "RESULT: success")
	r2, err := rri.ReadRRIFrame(conn)
	require.NoError(t, err)
	assert.Contains(t, string(r2), "Status: free")
}

func TestStatefulStartup(t *testing.T) {
	bin := buildRRIBinary(t)
	for name, tc := range map[string]struct {
		env  []string
		args []string
	}{
		"flag": {args: []string{"--mode=stateful", "--profile=denic-test"}},
		"env":  {env: []string{"RRI_MOCK_MODE=stateful", "RRI_MOCK_PROFILE=denic-test"}},
	} {
		t.Run(name, func(t *testing.T) {
			addr, lines := startBinary(t, bin, tc.env, 5, tc.args...)
			require.Len(t, lines, 5)
			assert.Contains(t, lines[0], "listening on")
			assert.Contains(t, lines[1], "max frame payload")
			assert.Equal(t, "mock-rri-server: mode stateful (documentation-based, not OT&E-verified)", lines[2])
			assert.Equal(t, "mock-rri-server: redemption 24h0m0s (source: preset denic-test)", lines[3])
			assert.Equal(t, "mock-rri-server: failed window 24h0m0s (source: preset denic-test)", lines[4])
			checkFree(t, addr)
		})
	}
}

func TestStatefulAdminLine(t *testing.T) {
	bin := buildRRIBinary(t)
	_, lines := startBinary(t, bin, nil, 6, "--mode=stateful", "--admin-addr=127.0.0.1:0")
	require.Len(t, lines, 6)
	assert.True(t, strings.HasPrefix(lines[5], "mock-rri-server: admin listening on 127.0.0.1:"), lines[5])
}

func TestScriptedWarnsOnStatefulOnlyInput(t *testing.T) {
	bin := buildRRIBinary(t)
	_, lines := startBinary(t, bin, nil, 3, "--profile=denic-test")
	require.Len(t, lines, 3)
	assert.Equal(t, "mock-rri-server: warning: --profile only applies with --mode=stateful; ignored", lines[2])
}

func TestFaultMismatchEnvScripted(t *testing.T) {
	bin := buildRRIBinary(t)
	addr, _ := startBinary(t, bin, []string{"RRI_MOCK_FAULT_MISMATCH=domain:check"}, 2)
	var conn net.Conn
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		conn = c
		return err == nil
	}, 5*time.Second, 20*time.Millisecond)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	require.NoError(t, rri.WriteRRIFrame(conn, []byte("version: 5.0\naction: CHECK\nobject: domain\ndomain: a.de\n")))
	r, err := rri.ReadRRIFrame(conn)
	require.NoError(t, err)
	assert.Contains(t, string(r), "Domain: mismatch-a.de")
}
