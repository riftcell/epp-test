//go:build unit

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func runSizeScript(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	script, err := filepath.Abs("../../scripts/size-check.sh")
	require.NoError(t, err)
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "SIZE_CHECK_REPO="+filepath.Dir(filepath.Dir(script)))
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else {
		require.NoError(t, err)
	}
	return so.String(), se.String(), code
}

func TestSizeCheckScript(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mock-epp-server"), bytes.Repeat([]byte("x"), 100), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mock-rri-server"), bytes.Repeat([]byte("x"), 50), 0o755))
	budget := filepath.Join(dir, "budget.txt")
	write := func(s string) { require.NoError(t, os.WriteFile(budget, []byte(s), 0o644)) }

	write("# c\n\nmock-epp-server=100\nmock-rri-server=60\n")
	out, _, code := runSizeScript(t, "--bin-dir", dir, "--budget", budget)
	require.Equal(t, 0, code)
	require.Contains(t, out, "ok   mock-epp-server: size=100 budget=100")

	write("mock-epp-server=95\nmock-rri-server=60\n")
	_, errOut, code := runSizeScript(t, "--bin-dir", dir, "--budget", budget)
	require.Equal(t, 1, code)
	require.Contains(t, errOut, "mock-epp-server: size=")
	require.Contains(t, errOut, "budget=")
	require.Contains(t, errOut, "over by 5 bytes")

	write("mock-epp-server=100\n")
	_, errOut, code = runSizeScript(t, "--bin-dir", dir, "--budget", budget)
	require.Equal(t, 2, code)
	require.Contains(t, errOut, "no budget for mock-rri-server")

	out, _, code = runSizeScript(t, "--bin-dir", dir, "--print")
	require.Equal(t, 0, code)
	require.True(t, strings.Contains(out, "mock-epp-server=100") && strings.Contains(out, "mock-rri-server=50"))
}
