//go:build unit

package rrisim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyPreset(t *testing.T) {
	h := time.Hour
	cases := []struct {
		name   string
		in     Config
		preset string
		ex     Explicit
		red    time.Duration
		fw     time.Duration
		auth   string
	}{
		{"empty", Config{Redemption: 48 * h}, "", Explicit{}, 48 * h, 0, ""},
		{"generic", Config{}, "generic", Explicit{}, 0, 0, ""},
		{"denic", Config{}, "denic-test", Explicit{}, 24 * h, 24 * h, "secret"},
		{"explicit", Config{Redemption: 48 * h}, "denic-test", Explicit{Redemption: true}, 48 * h, 24 * h, "secret"},
	}
	for _, c := range cases {
		got, err := ApplyPreset(c.in, c.preset, c.ex)
		require.NoError(t, err, c.name)
		assert.Equal(t, c.red, got.Redemption, c.name)
		assert.Equal(t, c.fw, got.FailedWindow, c.name)
		assert.Equal(t, c.auth, got.AuthInfo2Fixed, c.name)
	}
	_, err := ApplyPreset(Config{}, "x", Explicit{})
	assert.EqualError(t, err, `unknown preset "x" (want generic or denic-test)`)
}
