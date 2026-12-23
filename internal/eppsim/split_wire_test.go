//go:build unit

package eppsim

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

// recConn records the size and time of every Write.
type recConn struct {
	net.Conn
	mu     sync.Mutex
	sizes  []int
	stamps []time.Time
}

func (r *recConn) Write(b []byte) (int, error) {
	r.mu.Lock()
	r.sizes = append(r.sizes, len(b))
	r.stamps = append(r.stamps, time.Now())
	r.mu.Unlock()
	return r.Conn.Write(b) //nolint:wrapcheck // test wrapper
}

// pipeServe runs handleConn on one end of a pipe and returns the client end plus the recorder.
func pipeServe(t *testing.T, s *Server) (net.Conn, *recConn) {
	t.Helper()
	cl, sv := net.Pipe()
	rec := &recConn{Conn: sv}
	go s.handleConn(rec)
	t.Cleanup(func() { _ = cl.Close() }) //nolint:errcheck // test teardown
	return cl, rec
}

func TestSplitWritesGreetingStraddlesHeader(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{SplitWrites: "5"}, t))
	cl, rec := pipeServe(t, s)
	require.NoError(t, cl.SetReadDeadline(time.Now().Add(2*time.Second)))
	body, err := frame.ReadFrame(cl)
	require.NoError(t, err)
	assert.Contains(t, string(body), "greeting")
	rec.mu.Lock()
	defer rec.mu.Unlock()
	total := 0
	for _, n := range rec.sizes {
		assert.LessOrEqual(t, n, 5)
		total += n
	}
	assert.Equal(t, len(body)+4, total)
	assert.Equal(t, 5, rec.sizes[0], "first piece covers the 4-byte header plus one body byte")
}

func TestSplitWritesDelayBetweenPieces(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{SplitWrites: "100,20ms"}, t))
	cl, rec := pipeServe(t, s)
	require.NoError(t, cl.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err := frame.ReadFrame(cl)
	require.NoError(t, err)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	require.GreaterOrEqual(t, len(rec.stamps), 2)
	assert.GreaterOrEqual(t, rec.stamps[1].Sub(rec.stamps[0]), 15*time.Millisecond)
}

func TestNoSplitBytesUnchanged(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{}, t))
	cl, rec := pipeServe(t, s)
	require.NoError(t, cl.SetReadDeadline(time.Now().Add(2*time.Second)))
	body, err := frame.ReadFrame(cl)
	require.NoError(t, err)
	assert.Equal(t, greeting(), body)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	assert.Equal(t, []int{4, len(body)}, rec.sizes)
}

func loginTimed(t *testing.T, addr, id string) (string, time.Duration) {
	t.Helper()
	c := dialServer(t, addr)
	start := time.Now()
	got := roundTrip(t, c, loginAs(id, "p", "L-1"))
	return got, time.Since(start)
}

func TestLoginDelayAppliesToEveryOutcome(t *testing.T) {
	for _, mode := range []string{"", "always"} {
		s := New(statelessCfg(fault.FaultProfile{LoginDelay: "150ms", LoginMode: mode, ResponseDelay: "1ms"}, t))
		addr := startServer(t, s)
		_, d := loginTimed(t, addr, "u")
		assert.GreaterOrEqual(t, d, 140*time.Millisecond, "mode %q", mode)
	}
}

func TestLoginDelayDoesNotDelayHello(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{LoginDelay: "300ms"}, t))
	c := dialServer(t, startServer(t, s))
	start := time.Now()
	roundTrip(t, c, eppCmd(`<hello/>`, "H-1"))
	assert.Less(t, time.Since(start), 200*time.Millisecond)
}

func TestLoginDelayHangStartsAfterDelay(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{LoginDelay: "150ms", LoginMode: "hang"}, t))
	c := dialServer(t, startServer(t, s))
	require.NoError(t, frame.WriteFrame(c, []byte(loginAs("u", "p", "L-1"))))
	require.NoError(t, c.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
	_, err := frame.ReadFrame(c)
	require.Error(t, err)
}

func TestLoginsScopeDelayAndDeny(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{Logins: []string{"slow"}, LoginDelay: "150ms"}, t))
	addr := startServer(t, s)
	_, slow := loginTimed(t, addr, "slow")
	_, fast := loginTimed(t, addr, "fast")
	assert.GreaterOrEqual(t, slow, 140*time.Millisecond)
	assert.Less(t, fast, 100*time.Millisecond)

	s2 := New(statelessCfg(fault.FaultProfile{Logins: []string{"x"}, LoginMode: "always"}, t))
	addr2 := startServer(t, s2)
	gx, _ := loginTimed(t, addr2, "x")
	gy, _ := loginTimed(t, addr2, "y")
	assert.Contains(t, gx, `code="2200"`)
	assert.Contains(t, gy, `code="1000"`)
}
