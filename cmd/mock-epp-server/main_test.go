//go:build unit

package main

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
