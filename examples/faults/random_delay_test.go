//go:build unit

package faults_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// randomDelay draws every response delay from 50ms to 500ms (FAULT-08).
const randomDelay = `response_delay: 50ms-500ms
`

// loginDelay delays only the login response (DOC-10).
const loginDelay = `login_delay: 300ms
`

// loginDelayDisconnect shows that the login delay also comes before a disconnect.
const loginDelayDisconnect = `login_delay: 300ms
login_mode: disconnect
`

// responseDelayOnly delays commands but never the greeting or the login.
const responseDelayOnly = `response_delay: 300ms
`

// TestSeededRangeIsReproducible shows what --rand-seed does: connection N with seed S always draws
// the same delays, so a failing run can be replayed.
func TestSeededRangeIsReproducible(t *testing.T) {
	p, err := fault.ParseProfile([]byte(randomDelay))
	require.NoError(t, err)

	draw := func(seed, conn uint64) []time.Duration {
		e := fault.NewFaultEngine(p, fault.WithSeed(seed, conn))
		var out []time.Duration
		for range 6 {
			_, d := e.OnOperation("<check/>")
			out = append(out, d)
		}
		return out
	}
	first, second := draw(42, 1), draw(42, 1)
	assert.Equal(t, first, second, "same seed and connection number give the same delays")
	assert.NotEqual(t, first, draw(42, 2), "another connection draws a different sequence")
	for _, d := range first {
		assert.GreaterOrEqual(t, d, 50*time.Millisecond)
		assert.LessOrEqual(t, d, 500*time.Millisecond)
	}
}

func TestRangeAppliesToCommands(t *testing.T) {
	p, err := fault.ParseProfile([]byte(randomDelay))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p), eppmock.WithRandSeed(42))
	conn, resp := loginAs(t, sim, "reg-a")
	require.Contains(t, resp, `code="1000"`)

	start := time.Now()
	assert.Contains(t, send(t, conn, checkXML("a.example")), `code="1000"`)
	assert.GreaterOrEqual(t, time.Since(start), 50*time.Millisecond)
}

func TestLoginDelay(t *testing.T) {
	p, err := fault.ParseProfile([]byte(loginDelay))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))

	conn := dialGreeted(t, sim)
	start := time.Now()
	assert.Contains(t, send(t, conn, loginXML("reg-a")), `code="1000"`)
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond)

	start = time.Now()
	assert.Contains(t, send(t, conn, checkXML("a.example")), `code="1000"`)
	assert.Less(t, time.Since(start), 200*time.Millisecond, "login_delay does not slow commands")
}

func TestResponseDelayDoesNotDelayLogin(t *testing.T) {
	p, err := fault.ParseProfile([]byte(responseDelayOnly))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))

	start := time.Now()
	conn, resp := loginAs(t, sim, "reg-a")
	assert.Contains(t, resp, `code="1000"`)
	assert.Less(t, time.Since(start), 200*time.Millisecond, "greeting and login skip response_delay")

	start = time.Now()
	assert.Contains(t, send(t, conn, checkXML("a.example")), `code="1000"`)
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond)
}

func TestLoginDelayComesBeforeDisconnect(t *testing.T) {
	p, err := fault.ParseProfile([]byte(loginDelayDisconnect))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))

	conn := dialGreeted(t, sim)
	start := time.Now()
	require.NoError(t, eppmock.WriteFrame(conn, []byte(loginXML("reg-a"))))
	_, err = eppmock.ReadFrame(conn)
	require.Error(t, err, "the server closes instead of answering")
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond, "the close happens only after the delay")
}
