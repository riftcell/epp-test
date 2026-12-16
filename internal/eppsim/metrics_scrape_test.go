//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricsStateful(t *testing.T) {
	s := New(Config{ClockStart: ctlStart, RandSeed: 7, Seed: mustSeed(t, ctlSeedYAML), Version: "9.9"})
	_, err := s.Enqueue("a", "one", "")
	require.NoError(t, err)
	_, err = s.Enqueue("a", "two", "")
	require.NoError(t, err)
	_, err = s.Enqueue("b", "three", "")
	require.NoError(t, err)
	before, err := s.State("")
	require.NoError(t, err)

	out := string(s.Metrics())
	assert.Contains(t, out, `epp_mock_build_info{version="9.9"} 1`)
	assert.Contains(t, out, `epp_mock_objects{type="domain"} 1`)
	assert.Contains(t, out, `epp_mock_objects{type="contact"} 1`)
	assert.Contains(t, out, `epp_mock_objects{type="host"} 0`)
	assert.Contains(t, out, "epp_mock_poll_queue_depth 3")
	assert.Contains(t, out, "epp_mock_clock_seconds ")
	assert.Equal(t, out, string(s.Metrics()))
	after, err := s.State("")
	require.NoError(t, err)
	assert.Equal(t, before, after)
	m, err := s.Enqueue("a", "four", "")
	require.NoError(t, err)
	assert.Equal(t, "4", m.ID) // scrapes consumed no message IDs

	s.metrics.Connection()
	require.NoError(t, s.Reset())
	assert.Contains(t, string(s.Metrics()), "epp_mock_connections_total 1")
}

func TestMetricsRegistrarScopeSums(t *testing.T) {
	s := New(Config{ClockStart: ctlStart, RandSeed: 7, StateScope: ScopeRegistrar})
	for _, id := range []string{"a", "b"} {
		_, err := s.Enqueue(id, "x", "")
		require.NoError(t, err)
	}
	assert.Contains(t, string(s.Metrics()), "epp_mock_poll_queue_depth 2")
}

func TestMetricsStatelessAndConnectionScope(t *testing.T) {
	for _, cfg := range []Config{
		{Mode: ModeStateless, ClockStart: ctlStart},
		{StateScope: ScopeConnection, ClockStart: ctlStart},
	} {
		out := string(New(cfg).Metrics())
		assert.Contains(t, out, "epp_mock_sessions_active 0")
		assert.NotContains(t, out, "epp_mock_objects")
		assert.NotContains(t, out, "epp_mock_poll_queue_depth")
		assert.NotContains(t, out, "epp_mock_clock_seconds")
	}
}
