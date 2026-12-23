//go:build unit

package promreg

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/metrics"
)

func scrape(t *testing.T, g metrics.Gauges) (string, string) {
	t.Helper()
	set := metrics.New("1.5.0")
	set.Connection()
	set.Command("domain:check", "1000")
	set.Command("login", "2200")
	set.Fault("login_hang")
	set.Replay(true)
	set.Login(true)
	set.Observe("login", "1000", 2*time.Millisecond)
	set.Observe("domain:check", "1000", 7*time.Millisecond)
	h := NewHandler(func() metrics.Snapshot { return set.Snapshot(g) })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	require.Equal(t, 200, rec.Code)
	return rec.Body.String(), rec.Header().Get("Content-Type")
}

func TestHandlerFamilies(t *testing.T) {
	body, ct := scrape(t, metrics.Gauges{Sessions: 1, State: &metrics.StateGauges{Domains: 2, Contacts: 1, Hosts: 3, PollDepth: 4, ClockUnix: 99}})
	assert.True(t, strings.HasPrefix(ct, "text/plain; version=0.0.4"), ct)
	for _, want := range []string{
		`epp_mock_build_info{version="1.5.0"} 1`,
		`epp_mock_connections_total 1`,
		`epp_mock_sessions_active 1`,
		`epp_mock_logins_total{result="ok"} 1`,
		`epp_mock_logins_total{result="failed"} 0`,
		`epp_mock_commands_total{code="1000",command="domain:check"} 1`,
		`epp_mock_faults_total{kind="login_hang"} 1`,
		`epp_mock_replay_total{result="hit"} 1`,
		`epp_mock_replay_total{result="miss"} 0`,
		`epp_mock_objects{type="domain"} 2`,
		`epp_mock_poll_queue_depth 4`,
		`epp_mock_clock_seconds 99`,
		`epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="+Inf"} 1`,
		`epp_mock_command_duration_seconds_count{command="domain:check",result_class="ok"} 1`,
	} {
		assert.Contains(t, body, want)
	}
}

func TestPrivateRegistry(t *testing.T) {
	body, _ := scrape(t, metrics.Gauges{})
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			continue
		}
		assert.Regexp(t, regexp.MustCompile(`^(# (HELP|TYPE) )?epp_mock_`), line)
	}
	assert.NotContains(t, body, "go_")
	assert.NotContains(t, body, "process_")
	assert.NotContains(t, body, "promhttp_")
}

func TestStateNilOmission(t *testing.T) {
	body, _ := scrape(t, metrics.Gauges{Sessions: 1})
	for _, n := range []string{"epp_mock_logins_total", "epp_mock_objects", "epp_mock_poll_queue_depth", "epp_mock_clock_seconds"} {
		assert.NotContains(t, body, n)
	}
	assert.Contains(t, body, `epp_mock_replay_total{result="hit"}`)
	assert.Contains(t, body, `epp_mock_replay_total{result="miss"}`)
}
