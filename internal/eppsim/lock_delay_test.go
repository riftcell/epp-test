//go:build unit

package eppsim

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

func statefulFaultCfg(t *testing.T, p fault.FaultProfile) Config {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	cfg := fixedCfg(t)
	cfg.Profile = p
	return cfg
}

func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("operation took longer than %s", d)
	}
}

func TestDelayedCommandDoesNotBlockResetOrOthers(t *testing.T) {
	s := New(statefulFaultCfg(t, fault.FaultProfile{
		PerOp: []fault.PerOpRule{{Match: "domain:create", Delay: "600ms"}},
	}))
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	require.NoError(t, frame.WriteFrame(a, []byte(domCreate("slow.example", "C-1"))))
	time.Sleep(100 * time.Millisecond) // let A enter its delay

	within(t, 300*time.Millisecond, func() { assert.NoError(t, s.Reset()) })
	within(t, 300*time.Millisecond, func() {
		b := connAs(t, addr, "reg-b")
		assert.Contains(t, roundTrip(t, b, domCheck("other.example", "K-1")), `code="1000"`)
	})

	// A's session predates the reset: its connection is dropped once the delay ends.
	require.NoError(t, a.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, err := frame.ReadFrame(a)
	require.Error(t, err)

	c := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, c, domInfo("slow.example", "", "", "I-1")), `code="2303"`)
}

func TestDisconnectAfterCountsHelloAndChecks(t *testing.T) {
	s := New(statefulFaultCfg(t, fault.FaultProfile{DisconnectAfter: 2}))
	addr := startServer(t, s)
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
	assert.Contains(t, roundTrip(t, c, loginAs("reg-a", "pw", "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "K-1")), `code="1000"`)
	require.NoError(t, frame.WriteFrame(c, []byte(domCheck("b.example", "K-2"))))
	expectClosed(t, c)
}

func TestRejectedCommandsStillDelayed(t *testing.T) {
	s := New(statefulFaultCfg(t, fault.FaultProfile{ResponseDelay: "1ms",
		PerOp: []fault.PerOpRule{{Match: "domain:check", Delay: "150ms"}}}))
	c := dialServer(t, startServer(t, s))
	start := time.Now()
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "K-1")), `code="2002"`)
	assert.GreaterOrEqual(t, time.Since(start), 140*time.Millisecond)
}

func TestStatefulLoginScopedHang(t *testing.T) {
	s := New(statefulFaultCfg(t, fault.FaultProfile{Logins: []string{"fault-login-hang"}, LoginMode: "hang"}))
	addr := startServer(t, s)
	h := dialServer(t, addr)
	require.NoError(t, frame.WriteFrame(h, []byte(loginAs("fault-login-hang", "pw", "L-1"))))
	require.NoError(t, h.SetReadDeadline(time.Now().Add(300*time.Millisecond)))
	_, err := frame.ReadFrame(h)
	var ne net.Error
	require.ErrorAs(t, err, &ne)
	assert.True(t, ne.Timeout())

	o := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, o, loginAs("other", "pw", "L-2")), `code="1000"`)
}

func TestStatefulLoginDelayAllOutcomes(t *testing.T) {
	timed := func(addr, id string) (string, time.Duration, error) {
		c := dialServer(t, addr)
		start := time.Now()
		require.NoError(t, frame.WriteFrame(c, []byte(loginAs(id, "pw", "L-1"))))
		require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
		b, err := frame.ReadFrame(c)
		return string(b), time.Since(start), err
	}
	// allow, with Reset and a following command unaffected by the sleep
	s := New(statefulFaultCfg(t, fault.FaultProfile{LoginDelay: "200ms"}))
	addr := startServer(t, s)
	_, d, err := timed(addr, "reg-a")
	require.NoError(t, err)
	assert.GreaterOrEqual(t, d, 190*time.Millisecond)
	// Reset (which closes connections) returns promptly while a login sleeps.
	go func() { _, _, _ = timed(addr, "reg-b") }()
	time.Sleep(50 * time.Millisecond)
	within(t, 100*time.Millisecond, func() { assert.NoError(t, s.Reset()) })
	c := connAs(t, addr, "reg-a")
	start := time.Now()
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "K-1")), `code="1000"`)
	assert.Less(t, time.Since(start), 150*time.Millisecond)

	// disconnect
	s = New(statefulFaultCfg(t, fault.FaultProfile{LoginDelay: "200ms", LoginMode: "disconnect"}))
	_, d, err = timed(startServer(t, s), "reg-a")
	require.Error(t, err)
	assert.GreaterOrEqual(t, d, 190*time.Millisecond)

	// deny (wrong password, strict passwords not required: use always mode)
	s = New(statefulFaultCfg(t, fault.FaultProfile{LoginDelay: "200ms", LoginMode: "always"}))
	got, d, err := timed(startServer(t, s), "reg-a")
	require.NoError(t, err)
	assert.Contains(t, got, `code="2200"`)
	assert.GreaterOrEqual(t, d, 190*time.Millisecond)

	// response_delay alone does not delay login
	s = New(statefulFaultCfg(t, fault.FaultProfile{ResponseDelay: "400ms"}))
	_, d, err = timed(startServer(t, s), "reg-a")
	require.NoError(t, err)
	assert.Less(t, d, 300*time.Millisecond)
}

func TestStatefulPerOpLoginScope(t *testing.T) {
	s := New(statefulFaultCfg(t, fault.FaultProfile{
		PerOp: []fault.PerOpRule{{Match: "domain:check", Logins: []string{"alice"}, Delay: "300ms"}},
	}))
	addr := startServer(t, s)
	alice, bob := connAs(t, addr, "alice"), connAs(t, addr, "bob")
	start := time.Now()
	roundTrip(t, bob, domCheck("a.example", "K-1"))
	assert.Less(t, time.Since(start), 200*time.Millisecond)
	start = time.Now()
	roundTrip(t, alice, domCheck("a.example", "K-2"))
	assert.GreaterOrEqual(t, time.Since(start), 290*time.Millisecond)
}

func TestStatefulScopedMalformedFrame(t *testing.T) {
	s := New(statefulFaultCfg(t, fault.FaultProfile{Logins: []string{"alice"}, MalformedFrame: "truncate_close"}))
	addr := startServer(t, s)
	alice, bob := connAs(t, addr, "alice"), connAs(t, addr, "bob")
	assert.Contains(t, roundTrip(t, bob, domCheck("a.example", "K-1")), `code="1000"`)
	require.NoError(t, frame.WriteFrame(alice, []byte(domCheck("a.example", "K-2"))))
	require.NoError(t, alice.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err := frame.ReadFrame(alice)
	require.Error(t, err)
}
