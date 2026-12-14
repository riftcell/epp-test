//go:build unit

package seed

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var offStart = time.Date(2024, 1, 31, 12, 0, 0, 0, time.UTC)

func TestParseOffset(t *testing.T) {
	tests := []struct {
		in   string
		want Offset
	}{
		{"+1y", Offset{Months: 12}},
		{"-1y", Offset{Months: -12}},
		{"+6m", Offset{Months: 6}},
		{"+30m", Offset{Months: 30}},
		{"+6mo", Offset{Months: 6}},
		{"+90min", Offset{Dur: 90 * time.Minute}},
		{"-30d", Offset{Dur: -720 * time.Hour}},
		{"+36h", Offset{Dur: 36 * time.Hour}},
		{"36h", Offset{Dur: 36 * time.Hour}},
		{"1h30m", Offset{Dur: 90 * time.Minute}},
		{"90s", Offset{Dur: 90 * time.Second}},
		{"-2h45m", Offset{Dur: -165 * time.Minute}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseOffset(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	for _, bad := range []string{"", "+", "1x", "+1.5y", "y"} {
		t.Run("bad "+bad, func(t *testing.T) {
			_, err := ParseOffset(bad)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "use a signed number with y (years)")
		})
	}
}

func TestOffsetApply(t *testing.T) {
	o, _ := ParseOffset("+1y")
	assert.Equal(t, time.Date(2025, 2, 28, 0, 0, 0, 0, time.UTC), o.Apply(time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)))
	o, _ = ParseOffset("+1m")
	assert.Equal(t, time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC), o.Apply(offStart))
}

func TestDateSpecResolve(t *testing.T) {
	got, err := DateSpec("").Resolve(offStart)
	require.NoError(t, err)
	assert.True(t, got.IsZero())

	got, err = DateSpec("2027-03-04T05:06:07Z").Resolve(offStart)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2027, 3, 4, 5, 6, 7, 0, time.UTC), got)

	got, err = DateSpec("2027-03-04").Resolve(offStart)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC), got)

	got, err = DateSpec("+1y").Resolve(offStart)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2025, 1, 31, 12, 0, 0, 0, time.UTC), got)

	got, err = DateSpec("-30d").Resolve(offStart)
	require.NoError(t, err)
	assert.Equal(t, offStart.Add(-720*time.Hour), got)

	_, err = DateSpec("30d").Resolve(offStart)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "relative dates need a leading + or -")

	_, err = DateSpec("garbage").Resolve(offStart)
	require.Error(t, err)
}
