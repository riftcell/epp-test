//go:build unit

package metrics

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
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
