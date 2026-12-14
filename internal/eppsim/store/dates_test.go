//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	require.NoError(t, err)
	return v
}

func TestAddMonths(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"2026-01-31T10:00:00Z", 1, "2026-02-28T10:00:00Z"},
		{"2028-01-31T10:00:00Z", 1, "2028-02-29T10:00:00Z"},
		{"2026-08-31T10:00:00Z", 1, "2026-09-30T10:00:00Z"},
		{"2026-12-31T10:00:00Z", 2, "2027-02-28T10:00:00Z"},
		{"2024-02-29T10:00:00Z", 12, "2025-02-28T10:00:00Z"},
		{"2024-02-29T10:00:00Z", 48, "2028-02-29T10:00:00Z"},
		{"2026-01-15T10:00:00Z", 6, "2026-07-15T10:00:00Z"},
		{"2026-01-15T10:00:00Z", 120, "2036-01-15T10:00:00Z"},
		{"2026-01-15T10:00:00Z", 0, "2026-01-15T10:00:00Z"},
	} {
		got := AddMonths(mustTime(t, c.in), c.n)
		assert.True(t, mustTime(t, c.want).Equal(got), "%s + %dm = %s, want %s", c.in, c.n, got.Format(time.RFC3339), c.want)
	}
}

func kindOf(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	require.ErrorAs(t, err, &e)
	return e
}

func TestPeriodToMonths(t *testing.T) {
	for _, c := range []struct {
		v, u string
		want int
	}{{"", "", 12}, {"1", "y", 12}, {"1", "", 12}, {" 2 ", "y", 24}, {"10", "y", 120}, {"12", "m", 12}, {"120", "m", 120}} {
		got, err := periodToMonths(c.v, c.u)
		require.NoError(t, err)
		assert.Equal(t, c.want, got)
	}
	for _, c := range [][2]string{{"0", "y"}, {"11", "y"}, {"100", "y"}, {"11", "m"}, {"121", "m"}, {"0", "m"}, {"-1", "y"}} {
		_, err := periodToMonths(c[0], c[1])
		e := kindOf(t, err)
		assert.Equal(t, KindPolicy, e.Kind, "%v", c)
		assert.Equal(t, "domain:period", e.Value)
	}
	for _, c := range [][3]string{{"x", "y", "x"}, {"1.5", "y", "1.5"}, {"1", "d", "d"}} {
		_, err := periodToMonths(c[0], c[1])
		e := kindOf(t, err)
		assert.Equal(t, KindSyntax, e.Kind)
		assert.Equal(t, c[2], e.Value)
	}
}

func TestCheckCurExpDate(t *testing.T) {
	ex := mustTime(t, "2027-01-15T10:00:00Z")
	assert.NoError(t, checkCurExpDate("2027-01-15", ex))
	assert.NoError(t, checkCurExpDate("2027-01-15T10:00:00Z", ex))
	e := kindOf(t, checkCurExpDate("", ex))
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "domain:curExpDate", e.Value)
	e = kindOf(t, checkCurExpDate("2027-01-14", ex))
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "2027-01-14", e.Value)
	assert.Equal(t, KindSyntax, kindOf(t, checkCurExpDate("15.01.2027", ex)).Kind)
}
