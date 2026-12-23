//go:build unit

package rrimetrics

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func render(t *testing.T, m *Metrics) string {
	t.Helper()
	var sb strings.Builder
	require.NoError(t, m.Render(&sb))
	return sb.String()
}

func TestCommandCounters(t *testing.T) {
	m := New("v1")
	m.Command("CHECK", true, time.Millisecond)
	m.Command("check", true, time.Millisecond)
	m.Command("check", false, time.Millisecond)
	m.Connection()
	m.SessionOpen()
	m.Login(true)
	m.Login(false)
	out := render(t, m)
	require.Contains(t, out, `rri_mock_commands_total{action="check",result="success"} 2`)
	require.Contains(t, out, `rri_mock_commands_total{action="check",result="failed"} 1`)
	require.Contains(t, out, "rri_mock_connections_total 1")
	require.Contains(t, out, "rri_mock_sessions_active 1")
	require.Contains(t, out, `rri_mock_logins_total{result="success"} 1`)
	require.Contains(t, out, `rri_mock_build_info{version="v1"} 1`)
}

func TestHistogramCumulative(t *testing.T) {
	m := New("")
	m.Command("info", true, 80*time.Microsecond)
	m.Command("info", true, 2*time.Millisecond)
	m.Command("info", true, 10*time.Second)
	out := render(t, m)
	require.Contains(t, out, `rri_mock_command_duration_seconds_bucket{action="info",result="success",le="0.0001"} 1`)
	require.Contains(t, out, `rri_mock_command_duration_seconds_bucket{action="info",result="success",le="0.0025"} 2`)
	require.Contains(t, out, `rri_mock_command_duration_seconds_bucket{action="info",result="success",le="5"} 2`)
	require.Contains(t, out, `rri_mock_command_duration_seconds_bucket{action="info",result="success",le="+Inf"} 3`)
	require.Contains(t, out, `rri_mock_command_duration_seconds_count{action="info",result="success"} 3`)
	require.Contains(t, out, `rri_mock_command_duration_seconds_sum{action="info",result="success"} 10.00208`)
}

func TestActionAllowlist(t *testing.T) {
	m := New("")
	m.Command("QUEUE-READ", true, 0)
	m.Command("bogus\"x", true, 0)
	out := render(t, m)
	require.Contains(t, out, `action="queue-read"`)
	require.Contains(t, out, `rri_mock_commands_total{action="other",result="success"} 1`)
	require.NotContains(t, out, "bogus")
}

func TestRenderDeterministic(t *testing.T) {
	m := New("")
	for _, a := range []string{"update", "check", "create", "info"} {
		m.Command(a, true, time.Millisecond)
	}
	m.SetGauges(2, 3, time.Unix(100, 0))
	a, b := render(t, m), render(t, m)
	require.Equal(t, a, b)
	require.Contains(t, a, "rri_mock_domains 2")
	require.Contains(t, a, "rri_mock_queue_depth 3")
	require.Contains(t, a, "rri_mock_clock_seconds 100")
}

func TestConcurrent(t *testing.T) {
	m := New("")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				m.Command("check", true, time.Microsecond)
				_ = render(t, m)
			}
		}()
	}
	wg.Wait()
	require.Contains(t, render(t, m), `rri_mock_commands_total{action="check",result="success"} 800`)
}
