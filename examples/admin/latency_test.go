//go:build unit

package admin_test

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	madmin "github.com/riftcell/epp-test/pkg/mock/admin"
)

// latencySample is the snippet shown in the docs.
const latencySample = `lat := sim.Latency()
s, ok := lat.Find("domain:check", "ok")
// s.Count is the number of answered domain:check commands; s.Buckets are cumulative, the last has UpperBound +Inf
// The sample is recorded just after the response write, so right after a command poll until ok (for example with require.Eventually)`

// TestLatencySample reads the in-process command latency histogram after one domain:check.
func TestLatencySample(t *testing.T) {
	sim := startSim(t)
	c, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	require.Contains(t, send(t, c, checkXML("example.com")), `code="1000"`)

	// The server records the sample after the response write returns, so the client can read the
	// response before the histogram has it: poll instead of reading once.
	var lat madmin.LatencySnapshot
	var s madmin.LatencySeries
	require.Eventually(t, func() bool {
		var ok bool
		lat = sim.Latency()
		s, ok = lat.Find("domain:check", "ok")
		return ok
	}, 2*time.Second, 5*time.Millisecond)
	assert.GreaterOrEqual(t, s.Count, uint64(1))
	require.NotEmpty(t, s.Buckets)
	assert.True(t, math.IsInf(s.Buckets[len(s.Buckets)-1].UpperBound, 1))

	_, ok := lat.Find("hello", "ok")
	assert.False(t, ok)
}
