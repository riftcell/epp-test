//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/pkg/fault"
	madmin "github.com/riftcell/epp-test/pkg/mock/admin"
)

func findSeries(s *Server, cmd, class string) (metrics.LatencySeries, bool) {
	for _, ls := range s.Snapshot().Latency {
		if ls.Command == cmd && ls.ResultClass == class {
			return ls, true
		}
	}
	return metrics.LatencySeries{}, false
}

func waitSeries(t *testing.T, s *Server, cmd, class string) metrics.LatencySeries {
	t.Helper()
	var got metrics.LatencySeries
	require.Eventually(t, func() bool {
		var ok bool
		got, ok = findSeries(s, cmd, class)
		return ok
	}, 2*time.Second, 10*time.Millisecond, "missing %s/%s", cmd, class)
	return got
}

func bucketIndex(t *testing.T, bound float64) int {
	t.Helper()
	for i, b := range metrics.LatencyBuckets {
		if b == bound {
			return i
		}
	}
	t.Fatalf("no bucket %v", bound)
	return -1
}

func TestLatencyIncludesFaultDelay(t *testing.T) {
	s, addr := metricsServer(t, Config{Mode: ModeStateless}, fault.FaultProfile{ResponseDelay: "30ms"})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domCheck("a.example", "L-1"))
	ls := waitSeries(t, s, "domain:check", "ok")
	assert.Equal(t, uint64(0), ls.Cumulative[bucketIndex(t, 0.025)])
	assert.Equal(t, uint64(1), ls.Cumulative[bucketIndex(t, 0.05)])
	assert.GreaterOrEqual(t, ls.Sum, 0.03)
}

func TestLatencySkipsHelloAndUnparsed(t *testing.T) {
	s, addr := metricsServer(t, Config{Mode: ModeStateless}, fault.FaultProfile{})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domCheck("a.example", "L-1"))
	waitSeries(t, s, "domain:check", "ok")
	for _, ls := range s.Snapshot().Latency {
		assert.NotEqual(t, "hello", ls.Command)
	}
	assert.NotContains(t, string(s.Metrics()), `command="hello",result_class`)
	assert.Len(t, s.Snapshot().Latency, 1)
}

func TestLatencyClassFromCode(t *testing.T) {
	s, addr := metricsServer(t, strictAuthCfg(), fault.FaultProfile{})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domLogin("reg-a", "wrong", "", "M-1"))
	waitSeries(t, s, "login", "client_error")
	roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "M-2"))
	waitSeries(t, s, "login", "ok")
}

func TestSnapshotMatchesText(t *testing.T) {
	s, addr := metricsServer(t, strictAuthCfg(), fault.FaultProfile{})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domLogin("reg-a", "wrong", "", "M-1"))
	roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "M-2"))
	roundTrip(t, c, domCheck("a.example", "M-3"))
	waitSeries(t, s, "domain:check", "ok")
	time.Sleep(50 * time.Millisecond)
	snap := s.Snapshot().Latency
	parsed, err := madmin.ParseLatency(s.Metrics())
	require.NoError(t, err)
	require.Len(t, parsed.Series, len(snap))
	for i, ps := range parsed.Series {
		assert.Equal(t, snap[i].Command, ps.Command)
		assert.Equal(t, snap[i].ResultClass, ps.ResultClass)
		assert.Equal(t, snap[i].Count, ps.Count)
		assert.InDelta(t, snap[i].Sum, ps.Sum, 1e-12)
	}
}
