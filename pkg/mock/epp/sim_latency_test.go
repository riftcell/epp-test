//go:build unit

package epp_test

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	"github.com/riftcell/epp-test/pkg/mock/epp"
)

func TestSimLatency(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	c.mustSend(eppOpen + `<check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name></domain:check></check>` + eppClose("c1"))

	require.Eventually(t, func() bool {
		l := sim.Latency()
		_, a := l.Find("login", "ok")
		_, b := l.Find("domain:check", "ok")
		return a && b
	}, 2*time.Second, 10*time.Millisecond)

	lat := sim.Latency()
	for _, s := range lat.Series {
		require.Len(t, s.Buckets, 17)
		assert.True(t, math.IsInf(s.Buckets[16].UpperBound, 1))
		assert.Equal(t, s.Count, s.Buckets[16].Count)
		assert.NotEqual(t, "hello", s.Command)
	}

	parsed, err := admin.ParseLatency(sim.Metrics())
	require.NoError(t, err)
	lat = sim.Latency()
	require.Len(t, parsed.Series, len(lat.Series))
	for i := range lat.Series {
		assert.Equal(t, lat.Series[i].Command, parsed.Series[i].Command)
		assert.Equal(t, lat.Series[i].Count, parsed.Series[i].Count)
		assert.InDelta(t, lat.Series[i].Sum, parsed.Series[i].Sum, 1e-12)
		require.Len(t, parsed.Series[i].Buckets, 17)
		for j, b := range lat.Series[i].Buckets {
			assert.Equal(t, b.Count, parsed.Series[i].Buckets[j].Count)
		}
	}
}
