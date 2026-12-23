//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDurationNone(t *testing.T) {
	for _, s := range []string{"none", "NONE", " none "} {
		d, err := ParseDurationNone(s)
		require.NoError(t, err, s)
		assert.Equal(t, DurationNone, d, s)
	}
	d, err := ParseDurationNone("0")
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), d)
	d, err = ParseDurationNone("5h")
	require.NoError(t, err)
	assert.Equal(t, 5*time.Hour, d)
	d, err = ParseDurationNone("-5s")
	require.NoError(t, err)
	assert.Equal(t, -5*time.Second, d)
	_, err = ParseDurationNone("abc")
	assert.Error(t, err)
}

func TestFormatDurationNone(t *testing.T) {
	assert.Equal(t, "none", FormatDuration(DurationNone))
	assert.Equal(t, "2h0m0s", FormatDuration(2*time.Hour))
}

func TestDurOrNone(t *testing.T) {
	def := 5 * 24 * time.Hour
	assert.Equal(t, time.Duration(0), durOr(DurationNone, def))
	assert.Equal(t, def, durOr(0, def))
	assert.Equal(t, def, durOr(-time.Second, def))
	assert.Equal(t, 3*time.Hour, durOr(3*time.Hour, def))
}
