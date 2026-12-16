//go:build unit

package eppsim

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

func TestResultCode(t *testing.T) {
	for in, want := range map[string]string{
		`<x><result code="1000"><msg>a</msg></result>`: "1000",
		`<result code="2306"/><result code="1000"/>`:   "2306",
		`<epp/>`:                "unparsed",
		`<result code="99999">`: "unparsed",
		`<result code="abc1">`:  "unparsed",
		`<result code="3000">`:  "unparsed",
		`<result code="10`:      "unparsed",
		``:                      "unparsed",
	} {
		assert.Equal(t, want, resultCode([]byte(in)), in)
	}
}

func TestCommandLabel(t *testing.T) {
	for in, want := range map[string]string{
		"hello": "hello", "login": "login", "logout": "logout", "domain:check": "domain:check", "poll": "poll",
		"": "other", "evilcmd": "other", "domain:evil": "other", "secret-1": "other",
	} {
		assert.Equal(t, want, commandLabel(in), in)
	}
}

func metricsServer(t *testing.T, cfg Config, p fault.FaultProfile) (*Server, string) {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	cfg.Profile = p
	s := New(cfg)
	return s, startServer(t, s)
}

func eventuallyMetric(t *testing.T, s *Server, want string) {
	t.Helper()
	assert.Eventually(t, func() bool { return strings.Contains(string(s.Metrics()), want) }, 2*time.Second, 10*time.Millisecond,
		"missing %q in\n%s", want, s.Metrics())
}

// dialRaw connects without reading the greeting and waits for the server to close.
func dialRaw(t *testing.T, addr string) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, _ = io.Copy(io.Discard, c) //nolint:errcheck // read until the server closes
}

func TestMetricsCommandsStateful(t *testing.T) {
	s, addr := metricsServer(t, strictAuthCfg(), fault.FaultProfile{})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domCheck("a.example", "M-0"))
	roundTrip(t, c, domLogin("reg-a", "wrong", "", "M-1"))
	roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "M-2"))
	roundTrip(t, c, domCheck("a.example", "M-3"))
	out := string(s.Metrics())
	assert.Contains(t, out, `epp_mock_commands_total{code="1000",command="hello"} 1`)
	assert.Contains(t, out, `epp_mock_commands_total{code="2002",command="domain:check"} 1`)
	assert.Contains(t, out, `epp_mock_commands_total{code="2200",command="login"} 1`)
	assert.Contains(t, out, `epp_mock_commands_total{code="1000",command="login"} 1`)
	assert.Contains(t, out, `epp_mock_commands_total{code="1000",command="domain:check"} 1`)
	assert.Contains(t, out, "epp_mock_connections_total 1")
	assert.Contains(t, out, `epp_mock_logins_total{result="ok"} 1`)
	assert.Contains(t, out, `epp_mock_logins_total{result="failed"} 1`)
}

func TestMetricsCommandsStateless(t *testing.T) {
	s, addr := metricsServer(t, Config{Mode: ModeStateless}, fault.FaultProfile{})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domCheck("a.example", "M-1"))
	roundTrip(t, c, "garbage not xml")
	out := string(s.Metrics())
	assert.Contains(t, out, `epp_mock_commands_total{code="1000",command="hello"} 1`)
	assert.Contains(t, out, `epp_mock_commands_total{code="1000",command="domain:check"} 1`)
	assert.Contains(t, out, `command="other"`)
}

func TestMetricsFaultKinds(t *testing.T) {
	t.Run("login_deny", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{LoginMode: "always"})
		roundTrip(t, dialServer(t, addr), loginAs("u", "p", "F-1"))
		out := string(s.Metrics())
		assert.Contains(t, out, `epp_mock_faults_total{kind="login_deny"} 1`)
		assert.Contains(t, out, `epp_mock_logins_total{result="failed"} 0`)
	})
	t.Run("login_hang", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{LoginMode: "hang"})
		c := dialServer(t, addr)
		require.NoError(t, frame.WriteFrame(c, []byte(loginAs("u", "p", "F-1"))))
		eventuallyMetric(t, s, `epp_mock_faults_total{kind="login_hang"} 1`)
	})
	t.Run("login_disconnect", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{LoginMode: "disconnect"})
		c := dialServer(t, addr)
		require.NoError(t, frame.WriteFrame(c, []byte(loginAs("u", "p", "F-1"))))
		eventuallyMetric(t, s, `epp_mock_faults_total{kind="login_disconnect"} 1`)
	})
	t.Run("command_disconnect", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{DisconnectAfter: 1})
		c := loggedInConn(t, addr)
		roundTrip(t, c, domCheck("a.example", "F-1"))
		require.NoError(t, frame.WriteFrame(c, []byte(domCheck("a.example", "F-2"))))
		eventuallyMetric(t, s, `epp_mock_faults_total{kind="command_disconnect"} 1`)
	})
	t.Run("delay", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{ResponseDelay: "5ms"})
		c := loggedInConn(t, addr)
		roundTrip(t, c, domCheck("a.example", "F-1"))
		assert.Contains(t, string(s.Metrics()), `epp_mock_faults_total{kind="delay"} 1`)
	})
	t.Run("malformed_frame", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{MalformedFrame: "garbage"})
		c := dialServer(t, addr)
		roundTrip(t, c, loginAs("u", "p", "F-1"))
		roundTrip(t, c, domCheck("a.example", "F-2"))
		roundTrip(t, c, domCheck("a.example", "F-3"))
		assert.Contains(t, string(s.Metrics()), `epp_mock_faults_total{kind="malformed_frame"} 1`)
	})
	t.Run("mismatch", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{FaultMismatch: "domain:create"})
		c := loggedInConn(t, addr)
		roundTrip(t, c, objCmd("domain", "create", objBody("domain", "create"), "F-1"))
		assert.Contains(t, string(s.Metrics()), `epp_mock_faults_total{kind="mismatch"} 1`)
	})
	t.Run("connect_disconnect", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{DisconnectAt: "pre-greeting"})
		dialRaw(t, addr)
		eventuallyMetric(t, s, `epp_mock_faults_total{kind="connect_disconnect"} 1`)
	})
	t.Run("greeting_disconnect", func(t *testing.T) {
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{DisconnectAt: "post-greeting"})
		dialRaw(t, addr)
		eventuallyMetric(t, s, `epp_mock_faults_total{kind="greeting_disconnect"} 1`)
		assert.NotContains(t, string(s.Metrics()), `epp_mock_commands_total{`)
	})
}

func TestMetricsReplay(t *testing.T) {
	cfg := replayCfg(replayRec(replayDomEx("a.example", "1000", replayDomInfoData("a.example"))))
	s, addr := metricsServer(t, cfg, fault.FaultProfile{})
	c := loggedInConn(t, addr)
	roundTrip(t, c, domInfo("a.example", "", "", "R-1"))
	out := string(s.Metrics())
	assert.Contains(t, out, `epp_mock_replay_total{result="hit"} 1`)
	assert.Contains(t, out, `epp_mock_replay_total{result="miss"} 0`)
	roundTrip(t, c, domInfo("b.example", "", "", "R-2"))
	out = string(s.Metrics())
	assert.Contains(t, out, `epp_mock_replay_total{result="hit"} 1`)
	assert.Contains(t, out, `epp_mock_replay_total{result="miss"} 1`)
	roundTrip(t, c, helloFrame())
	assert.Contains(t, string(s.Metrics()), `epp_mock_replay_total{result="miss"} 1`)
}

func TestMetricsReplayStrictAndStateless(t *testing.T) {
	for _, mode := range []Mode{ModeStateful, ModeStateless} {
		cfg := replayCfg(strictRec())
		cfg.Mode, cfg.ReplayStrict = mode, true
		s, addr := metricsServer(t, cfg, fault.FaultProfile{})
		c := dialServer(t, addr)
		if mode == ModeStateful {
			c = loggedInConn(t, addr)
		}
		roundTrip(t, c, domInfo("b.example", "", "", "S-1"))
		roundTrip(t, c, domInfo("a.example", "", "", "S-2"))
		out := string(s.Metrics())
		assert.Contains(t, out, `epp_mock_replay_total{result="hit"} 1`, mode)
		assert.Contains(t, out, `epp_mock_replay_total{result="miss"} 1`, mode)
	}
	cfg := replayCfg(strictRec())
	cfg.Mode = ModeStateless
	s, addr := metricsServer(t, cfg, fault.FaultProfile{})
	c := dialServer(t, addr)
	roundTrip(t, c, domInfo("zzz.example", "", "", "S-3"))
	assert.Contains(t, string(s.Metrics()), `epp_mock_replay_total{result="miss"} 1`)
}

func TestMetricsReplayUnconfigured(t *testing.T) {
	s, addr := metricsServer(t, Config{}, fault.FaultProfile{})
	roundTrip(t, loggedInConn(t, addr), domCheck("a.example", "U-1"))
	out := string(s.Metrics())
	assert.Contains(t, out, `epp_mock_replay_total{result="hit"} 0`)
	assert.Contains(t, out, `epp_mock_replay_total{result="miss"} 0`)
}

func TestMetricsSurviveReset(t *testing.T) {
	s, addr := metricsServer(t, Config{}, fault.FaultProfile{FaultMismatch: "domain:create"})
	c := loggedInConn(t, addr)
	roundTrip(t, c, objCmd("domain", "create", objBody("domain", "create"), "X-1"))
	counters := func() string {
		var keep []string
		for _, l := range strings.Split(string(s.Metrics()), "\n") {
			if strings.HasPrefix(l, "epp_mock_commands_total") || strings.HasPrefix(l, "epp_mock_faults_total") ||
				strings.HasPrefix(l, "epp_mock_replay_total") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	before := counters()
	require.NotEmpty(t, before)
	require.NoError(t, s.Reset())
	assert.Equal(t, before, counters())
}
