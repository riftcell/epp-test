//go:build unit

package admin_test

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// sessionsSample and loggerSample are the snippets shown in the docs.
const sessionsSample = `before := sim.Sessions()
// ... log in, log out, drop a connection ...
after := sim.Sessions()
logins := after.Registrars["reg-a"].Logins - before.Registrars["reg-a"].Logins`

const loggerSample = `sim := eppmock.NewSimServer(t, eppmock.WithLogger(t.Logf))
// or: eppmock.WithLogOutput(&buf); the last of the two options wins`

// recorder is a mutex-guarded log sink.
type recorder struct {
	mu    sync.Mutex
	lines []string
}

func (r *recorder) Printf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, fmt.Sprintf(format, args...))
}

func (r *recorder) joined() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.lines, "\n")
}

// lockedBuffer is a bytes.Buffer safe for the server's goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestSessionsBeforeAfter compares cumulative counters around a login, logout and dropped connection (MOCK-11).
func TestSessionsBeforeAfter(t *testing.T) {
	sim := startSim(t)
	before := sim.Sessions()

	c1, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	require.Contains(t, send(t, c1, logoutXML()), `code="1500"`)
	c2, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	require.Equal(t, 1, sim.Sessions().Registrars["reg-a"].Active)
	require.NoError(t, c2.Close())

	require.Eventually(t, func() bool {
		return sim.Sessions().Registrars["reg-a"].Disconnects-before.Registrars["reg-a"].Disconnects == 1
	}, eppTimeout, 10*1e6)
	after := sim.Sessions()
	assert.Equal(t, uint64(2), after.Registrars["reg-a"].Logins-before.Registrars["reg-a"].Logins)
	assert.Equal(t, uint64(1), after.Registrars["reg-a"].Logouts-before.Registrars["reg-a"].Logouts)

	// Reset closes sessions; Active is zero immediately afterwards.
	c3, _ := loginAs(t, sim, "reg-a", "secret")
	_ = c3
	require.NoError(t, sim.Reset())
	assert.Equal(t, 0, sim.Sessions().Active)
}

// TestWithLoggerRoutesToTestLog routes the simulator's log lines to a caller-supplied sink.
func TestWithLoggerRoutesToTestLog(t *testing.T) {
	rec := &recorder{}
	sim := startSim(t, eppmock.WithLogger(rec.Printf))
	_, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	assert.Contains(t, rec.joined(), "login clID=reg-a")
}

func TestWithLogOutput(t *testing.T) {
	buf := &lockedBuffer{}
	sim := startSim(t, eppmock.WithLogOutput(buf))
	_, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	assert.Contains(t, buf.String(), "login clID=reg-a")

	t.Run("lastOptionWins", func(t *testing.T) {
		buf := &lockedBuffer{}
		rec := &recorder{}
		sim := startSim(t, eppmock.WithLogOutput(buf), eppmock.WithLogger(rec.Printf))
		_, resp := loginAs(t, sim, "reg-a", "secret")
		require.Contains(t, resp, `code="1000"`)
		assert.Contains(t, rec.joined(), "login clID=reg-a")
		assert.NotContains(t, buf.String(), "login clID=reg-a")
	})
}
