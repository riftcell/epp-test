//go:build unit

package main

import (
	"bytes"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunHealthcheckDispatchIgnoresEnv(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() }) //nolint:errcheck // test
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close() //nolint:errcheck // test
		}
	}()
	// Invalid unrelated env must not matter: the dispatch precedes loadEnvDefaults.
	t.Setenv("EPP_MOCK_MODE", "bogus")
	t.Setenv("EPP_MOCK_ADDR", "127.0.0.1:1")
	t.Setenv("RRI_MOCK_ADDR", ln.Addr().String())
	assert.Equal(t, 0, run([]string{"healthcheck"}))
}

func TestRunHealthcheckUnhealthy(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Equal(t, 1, runHealthcheck([]string{"-timeout=200ms", "-addr", "127.0.0.1:1"}, &out, &errb))
	assert.Contains(t, errb.String(), "unhealthy")
}
