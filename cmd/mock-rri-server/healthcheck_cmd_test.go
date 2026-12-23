//go:build unit

package main

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHealthcheckSubcommand re-executes the test binary as the mock so main()'s dispatch is exercised.
func TestHealthcheckSubcommand(t *testing.T) {
	if os.Getenv("RRI_HC_CHILD") == "1" {
		os.Args = []string{"mock-rri-server", "healthcheck", "-timeout=200ms", "-target", "rri", "-addr", "127.0.0.1:1"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestHealthcheckSubcommand") //nolint:gosec // re-exec of own test binary
	cmd.Env = append(os.Environ(), "RRI_HC_CHILD=1")
	err := cmd.Run()
	var ee *exec.ExitError
	require.ErrorAs(t, err, &ee)
	assert.Equal(t, 1, ee.ExitCode())
}
