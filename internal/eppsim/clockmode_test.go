//go:build unit

package eppsim

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/pkg/epp/frame"
)

func TestParseClockMode(t *testing.T) {
	m, err := ParseClockMode("frozen")
	require.NoError(t, err)
	assert.Equal(t, ClockFrozen, m)
	m, err = ParseClockMode("running")
	require.NoError(t, err)
	assert.Equal(t, ClockRunning, m)
	for _, bad := range []string{"", "fast"} {
		_, err = ParseClockMode(bad)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "must be frozen or running")
	}
}

func TestClockModeDefaultFrozen(t *testing.T) {
	assert.False(t, New(Config{}).Clock().Running())
}

type fakeNow struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeNow) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeNow) add(d time.Duration) {
	f.mu.Lock()
	f.t = f.t.Add(d)
	f.mu.Unlock()
}

func TestClockModeRunning(t *testing.T) {
	start, err := time.Parse(time.RFC3339, wiringStart)
	require.NoError(t, err)
	fk := &fakeNow{t: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	s := New(Config{ClockMode: ClockRunning, ClockStart: start, nowFn: fk.now})
	assert.True(t, s.Clock().Running())
	assert.True(t, s.Clock().Now().Equal(start))
	fk.add(20 * time.Second)
	assert.True(t, s.Clock().Now().Equal(start.Add(20*time.Second)))

	c := dialServerRaw(t, startServer(t, s))
	assert.Contains(t, c, "<svDate>"+start.Add(20*time.Second).Format(time.RFC3339)+"</svDate>")
}

func TestConfigReachesRegistry(t *testing.T) {
	s := New(Config{Limits: Limits{MaxQueue: 1}})
	_, err := s.global.Enqueue("u", store.Message{Text: "a"})
	require.NoError(t, err)
	_, err = s.global.Enqueue("u", store.Message{Text: "b"})
	require.Error(t, err)
}

// dialServerRaw connects and returns the greeting frame body.
func dialServerRaw(t *testing.T, addr string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	b, err := frame.ReadFrame(c)
	require.NoError(t, err)
	return string(b)
}
