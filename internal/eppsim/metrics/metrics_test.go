//go:build unit

package metrics

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderStatelessOmitsState(t *testing.T) {
	out := string(New("1.4.0").Render(Gauges{Sessions: 2}))
	for _, want := range []string{`epp_mock_build_info{version="1.4.0"} 1`, "epp_mock_sessions_active 2", "epp_mock_connections_total 0",
		`epp_mock_replay_total{result="hit"} 0`, `epp_mock_replay_total{result="miss"} 0`} {
		assert.Contains(t, out, want)
	}
	for _, no := range []string{"epp_mock_objects", "epp_mock_poll_queue_depth", "epp_mock_clock_seconds", "epp_mock_logins_total"} {
		assert.NotContains(t, out, no)
	}
	assert.True(t, strings.HasSuffix(out, "\n"))
}

func TestRenderState(t *testing.T) {
	s := New("")
	s.Login(true)
	out := string(s.Render(Gauges{State: &StateGauges{Domains: 1, Contacts: 2, Hosts: 3, PollDepth: 4, ClockUnix: 1700000000}}))
	for _, want := range []string{`epp_mock_objects{type="contact"} 2`, `epp_mock_objects{type="domain"} 1`, `epp_mock_objects{type="host"} 3`,
		"epp_mock_poll_queue_depth 4", "epp_mock_clock_seconds 1700000000", `version="unknown"`, `epp_mock_logins_total{result="ok"} 1`} {
		assert.Contains(t, out, want)
	}
}

func TestCommandsSortedAndSanitized(t *testing.T) {
	s := New("v")
	s.Command("check", "1000")
	s.Command("check", "1000")
	s.Command("create", "2302")
	s.Command("evil\"name\n", "99999")
	s.Fault("bogus")
	s.Fault("delay")
	out := string(s.Render(Gauges{}))
	assert.Contains(t, out, `epp_mock_commands_total{code="1000",command="check"} 2`)
	assert.Contains(t, out, `epp_mock_commands_total{code="2302",command="create"} 1`)
	assert.Contains(t, out, `epp_mock_commands_total{code="unparsed",command="other"} 1`)
	assert.Contains(t, out, `epp_mock_faults_total{kind="other"} 1`)
	assert.Contains(t, out, `epp_mock_faults_total{kind="delay"} 1`)
	assert.Less(t, strings.Index(out, `code="1000"`), strings.Index(out, `code="2302"`))
	assert.True(t, bytes.Equal(s.Render(Gauges{}), s.Render(Gauges{})))
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "# HELP ") {
			assert.Equal(t, 1, strings.Count(out, l+"\n"))
		}
	}
}

func TestEscapeLabel(t *testing.T) {
	assert.Equal(t, `a\\b\"c\nd`, escapeLabel("a\\b\"c\nd"))
}

func TestNilSafeAndConcurrent(t *testing.T) {
	var n *Set
	n.Connection()
	n.Command("a", "1000")
	n.Login(true)
	n.Fault("x")
	n.Replay(true)
	assert.NotEmpty(t, n.Render(Gauges{}))

	s := New("v")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.Command("check", "1000"); s.Connection(); s.Replay(i%2 == 0) }()
	}
	wg.Wait()
	assert.Contains(t, string(s.Render(Gauges{})), `epp_mock_commands_total{code="1000",command="check"} 20`)
}

func TestResultClass(t *testing.T) {
	for code, want := range map[string]string{"1000": "ok", "1500": "ok", "2000": "client_error", "2499": "client_error", "2500": "server_error", "2599": "server_error"} {
		got, ok := ResultClass(code)
		assert.True(t, ok, code)
		assert.Equal(t, want, got, code)
	}
	for _, code := range []string{"2600", "unparsed", ""} {
		got, ok := ResultClass(code)
		assert.False(t, ok, code)
		assert.Equal(t, "", got)
	}
}

func TestObserveBuckets(t *testing.T) {
	s := New("v")
	s.Observe("domain:create", "1000", 20*time.Millisecond)
	s.Observe("domain:create", "1000", time.Millisecond)
	snap := s.Snapshot(Gauges{})
	require.Len(t, snap.Latency, 1)
	c := snap.Latency[0].Cumulative
	require.Len(t, c, len(LatencyBuckets))
	assert.Equal(t, uint64(1), c[4], "le=0.001 inclusive")
	assert.Equal(t, uint64(1), c[7], "le=0.01")
	assert.Equal(t, uint64(2), c[8], "le=0.025")
	assert.Equal(t, uint64(2), c[15])
	assert.Equal(t, uint64(2), snap.Latency[0].Count)
}

func TestObserveSkips(t *testing.T) {
	s := New("v")
	s.Observe("hello", "1000", time.Millisecond)
	s.Observe("login", "unparsed", time.Millisecond)
	s.Observe("login", "2600", time.Millisecond)
	assert.Empty(t, s.Snapshot(Gauges{}).Latency)
	s.Observe("x y", "1000", time.Millisecond)
	snap := s.Snapshot(Gauges{})
	require.Len(t, snap.Latency, 1)
	assert.Equal(t, "other", snap.Latency[0].Command)
	var nilSet *Set
	nilSet.Observe("login", "1000", time.Millisecond)
}

func TestSnapshotIsolated(t *testing.T) {
	s := New("v")
	s.Observe("login", "1000", time.Millisecond)
	s.Observe("check", "2303", time.Millisecond)
	s.Command("check", "1000")
	s.Fault("delay")
	snap := s.Snapshot(Gauges{Sessions: 3})
	require.Len(t, snap.Latency, 2)
	assert.Equal(t, "check", snap.Latency[0].Command)
	assert.Equal(t, []CommandCount{{Command: "check", Code: "1000", N: 1}}, snap.Commands)
	assert.Equal(t, []FaultCount{{Kind: "delay", N: 1}}, snap.Faults)
	snap.Latency[0].Cumulative[0] = 99
	snap.Latency[1].Count = 99
	again := s.Snapshot(Gauges{})
	assert.Equal(t, uint64(0), again.Latency[0].Cumulative[0])
	assert.Equal(t, uint64(1), again.Latency[1].Count)
}

func TestRenderLatency(t *testing.T) {
	s := New("v")
	s.Observe("login", "1000", 20*time.Millisecond)
	out := string(s.Render(Gauges{}))
	assert.Contains(t, out, "# TYPE epp_mock_command_duration_seconds histogram\n")
	assert.Contains(t, out, `epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="5e-05"} 0`)
	assert.Contains(t, out, `epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="0.025"} 1`)
	assert.Contains(t, out, `epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="+Inf"} 1`)
	assert.Contains(t, out, `epp_mock_command_duration_seconds_count{command="login",result_class="ok"} 1`)
	assert.Contains(t, out, `epp_mock_command_duration_seconds_sum{command="login",result_class="ok"} 0.02`)
	var les []float64
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "epp_mock_command_duration_seconds_bucket") {
			continue
		}
		le := line[strings.Index(line, `le="`)+4:]
		le = le[:strings.IndexByte(le, '"')]
		if le == "+Inf" {
			continue
		}
		f, err := strconv.ParseFloat(le, 64)
		require.NoError(t, err)
		les = append(les, f)
	}
	assert.Equal(t, LatencyBuckets, les)
}

func TestRenderUnchangedV14(t *testing.T) {
	out := string(New("1.5.0").Render(Gauges{Sessions: 2}))
	want := `# HELP epp_mock_build_info Build information
# TYPE epp_mock_build_info gauge
epp_mock_build_info{version="1.5.0"} 1
# HELP epp_mock_connections_total Total accepted client connections
# TYPE epp_mock_connections_total counter
epp_mock_connections_total 0
# HELP epp_mock_sessions_active Currently open client connections
# TYPE epp_mock_sessions_active gauge
epp_mock_sessions_active 2
# HELP epp_mock_commands_total Total commands by code and command
# TYPE epp_mock_commands_total counter
# HELP epp_mock_faults_total Total injected faults by kind
# TYPE epp_mock_faults_total counter
# HELP epp_mock_replay_total Total replay lookups by result
# TYPE epp_mock_replay_total counter
epp_mock_replay_total{result="hit"} 0
epp_mock_replay_total{result="miss"} 0
# HELP epp_mock_command_duration_seconds Command latency from frame read to response write, by command and result class
# TYPE epp_mock_command_duration_seconds histogram
`
	assert.Equal(t, want, out)
}
