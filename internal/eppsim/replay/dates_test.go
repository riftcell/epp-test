//go:build unit

package replay

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

func TestShiftValue(t *testing.T) {
	d := 306 * 24 * time.Hour
	cases := []struct {
		in, out string
		ok      bool
	}{
		{"2025-03-01T10:00:00.0Z", "2026-01-01T10:00:00.0Z", true},
		{"2025-03-01T12:00:00+02:00", "2026-01-01T12:00:00+02:00", true},
		{"2025-03-05", "2026-01-05", true},
		{"20250301", "20250301", false},
		{"2025-02-30T00:00:00Z", "2025-02-30T00:00:00Z", false},
		{"hello", "hello", false},
	}
	for _, c := range cases {
		got, ok := shiftValue(c.in, d)
		assert.Equal(t, c.ok, ok, c.in)
		assert.Equal(t, c.out, got, c.in)
	}
	_, ok := shiftValue("2025-03-01T10:00:00Z", 0)
	assert.False(t, ok)
}

func TestRecordingStart(t *testing.T) {
	rec := &record.Recording{Header: record.Header{Started: "2025-03-01T00:00:00Z"}}
	assert.Equal(t, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), recordingStart(rec))

	rec = &record.Recording{Exchanges: []record.Exchange{
		{Response: `<epp xmlns="urn:x"><a>nope</a></epp>`},
		{Response: `<epp xmlns="urn:x"><a>2025-05-02T00:00:00Z</a><b>2025-04-01T00:00:00Z</b></epp>`},
	}}
	assert.Equal(t, time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC), recordingStart(rec))

	assert.True(t, recordingStart(&record.Recording{}).IsZero())
}
