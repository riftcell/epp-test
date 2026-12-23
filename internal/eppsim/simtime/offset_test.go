//go:build unit

package simtime

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseOffset(t *testing.T) {
	o, err := ParseOffset("+30m")
	require.NoError(t, err)
	assert.Equal(t, Offset{Months: 30}, o)
	o, err = ParseOffset("+1y")
	require.NoError(t, err)
	assert.Equal(t, Offset{Months: 12}, o)
	o, err = ParseOffset("-30d")
	require.NoError(t, err)
	assert.Equal(t, Offset{Dur: -720 * time.Hour}, o)
	o, err = ParseOffset("1h30m")
	require.NoError(t, err)
	assert.Equal(t, Offset{Dur: 90 * time.Minute}, o)
	_, err = ParseOffset("bogus")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `invalid offset "bogus"`)
}

func TestAddMonthsClamp(t *testing.T) {
	in := time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC), AddMonths(in, 1))
	o, err := ParseOffset("+1m")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2027, 2, 28, 10, 0, 0, 0, time.UTC), o.Apply(in))
}
