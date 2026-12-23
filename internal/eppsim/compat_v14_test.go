//go:build unit

package eppsim

import (
	"bufio"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

// v1.4.0 truth. The forward-transfer-window rows may be changed only by phase
// 28 (LIFE-10 Advance behaviour), the forward-hostattr rows only by phase 33
// (hostAttr 2102), and the metrics series snapshot is a superset check so
// phase 30 (metrics registry) passes without edits. Any other change must go
// through a documented exception; the guard scripts/check-golden-v14.sh will
// fail otherwise. NEVER regenerate after the goldens were first committed.

var updateV14Compat = flag.Bool("update-v14-compat", false, "regenerate v1.4.0 forward goldens and metrics series snapshot (run once against v1.4.0 code)")

const (
	v14SeriesPath = "testdata/compat/v1.4.0-metrics-series.txt"
	// Phase 28 may change the transfer-window rows, phase 33 the hostattr rows.
	v14ForwardTransferWindow = "v1.4.0-forward-transfer-window-"
	v14ForwardHostAttr       = "v1.4.0-forward-hostattr-"
)

var v14Profiles = []string{"generic", "nicat", "internetx", "eurid"}

func v14Cfg(t *testing.T, profile string) Config {
	t.Helper()
	cfg := fixedCfg(t)
	if profile != "generic" {
		cfg.RegistryProfile = profile
	}
	return cfg
}

func v14Check(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "compat", name)
	got = goldenSvRe.ReplaceAllString(got, "mock-<N>")
	if *updateV14Compat {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644)) //nolint:gosec // test fixture
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
	require.NoError(t, err)
	assert.Equal(t, goldenSvRe.ReplaceAllString(string(want), "mock-<N>"), got)
}

type v14Rec struct{ b strings.Builder }

func (r *v14Rec) rt(t *testing.T, c net.Conn, who, req string) string {
	t.Helper()
	resp := roundTrip(t, c, req)
	fmt.Fprintf(&r.b, ">> [%s] %s\n<< %s\n", who, req, resp)
	return resp
}

func TestV14CompatTransferWindow(t *testing.T) {
	for _, profile := range v14Profiles {
		t.Run(profile, func(t *testing.T) {
			cfg := v14Cfg(t, profile)
			cfg.TransferWindow = 15 * time.Second
			s := New(cfg)
			addr := startServer(t, s)
			a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
			var r v14Rec
			r.rt(t, a, "reg-a", validContact(testRegistrant, "TW-1"))
			r.rt(t, a, "reg-a", domCreatePW("example.com", "pw-ex", "TW-2"))
			r.rt(t, a, "reg-a", hostCreate("ns1.example.com", "TW-3", "192.0.2.1"))
			r.rt(t, b, "reg-b", domTransfer("example.com", "request", "pw-ex", "", "", "TW-4"))
			s.Clock().Advance(15 * time.Second)
			r.b.WriteString("-- advance 15s\n")
			msg, err := s.Enqueue("reg-a", "v14 scripted message", "")
			fmt.Fprintf(&r.b, "-- enqueue err=%v text=%q\n", err, msg.Text)
			r.rt(t, b, "reg-b", domTransfer("example.com", "query", "", "", "", "TW-5"))
			r.rt(t, a, "reg-a", pollFrame("req", "", "TW-6"))
			v14Check(t, v14ForwardTransferWindow+profile+".golden", r.b.String())
		})
	}
}

func TestV14CompatHostAttr(t *testing.T) {
	for _, profile := range v14Profiles {
		t.Run(profile, func(t *testing.T) {
			addr := startServer(t, New(v14Cfg(t, profile)))
			c := connAs(t, addr, "reg-a")
			var r v14Rec
			r.rt(t, c, "reg-a", validContact(testRegistrant, "HA-1"))
			r.rt(t, c, "reg-a", objCmd("domain", "create", `<domain:name>h.example</domain:name><domain:ns><domain:hostAttr><domain:hostName>ns9.ext.net</domain:hostName></domain:hostAttr></domain:ns><domain:registrant>`+testRegistrant+`</domain:registrant>`, "HA-2"))
			r.rt(t, c, "reg-a", objCmd("domain", "create", `<domain:name>h2.example</domain:name><domain:ns><domain:hostAttr><domain:hostName>ns1.h2.example</domain:hostName><domain:hostAddr ip="v4">192.0.2.7</domain:hostAddr></domain:hostAttr></domain:ns><domain:registrant>`+testRegistrant+`</domain:registrant>`, "HA-3"))
			v14Check(t, v14ForwardHostAttr+profile+".golden", r.b.String())
		})
	}
}

// --- /metrics series snapshot -------------------------------------------

var metricLineRe = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{[^}]*\})?\s+\S+$`)
var labelPairRe = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\]|\\.)*)"`)

// parseSeries turns a Prometheus text exposition into series identities
// (name{k="v",...}, keys sorted, never sample values) and TYPE lines. The
// build_info version value is normalised because it is set at link time.
func parseSeries(raw string) map[string]struct{} {
	out := map[string]struct{}{}
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "", strings.HasPrefix(line, "# HELP"):
		case strings.HasPrefix(line, "# TYPE"):
			out[line] = struct{}{}
		case strings.HasPrefix(line, "#"):
		default:
			m := metricLineRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			id := m[1]
			if m[2] != "" {
				var kv []string
				for _, p := range labelPairRe.FindAllStringSubmatch(m[2], -1) {
					val := p[2]
					if m[1] == "epp_mock_build_info" && p[1] == "version" {
						val = "<version>"
					}
					kv = append(kv, fmt.Sprintf("%s=%q", p[1], val))
				}
				sort.Strings(kv)
				id += "{" + strings.Join(kv, ",") + "}"
			}
			out[id] = struct{}{}
		}
	}
	return out
}

func sortedKeys(m map[string]struct{}) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		ti, tj := strings.HasPrefix(ks[i], "# TYPE"), strings.HasPrefix(ks[j], "# TYPE")
		if ti != tj {
			return ti
		}
		return ks[i] < ks[j]
	})
	return ks
}

// missingSeries returns every snapshot entry absent from current; extra
// entries in current are allowed (superset semantics).
func missingSeries(snapshot, current map[string]struct{}) []string {
	var miss []string
	for _, k := range sortedKeys(snapshot) {
		if _, ok := current[k]; !ok {
			miss = append(miss, k)
		}
	}
	return miss
}

func waitMetric(t *testing.T, s *Server, want string) {
	t.Helper()
	eventuallyMetric(t, s, want)
}

// collectV14Series drives scripted traffic that exercises every command
// label, code, fault kind and replay result, and returns the union of the
// series identities scraped from all servers.
func collectV14Series(t *testing.T) map[string]struct{} {
	t.Helper()
	return collectV14SeriesWith(t, func(s *Server) string { return string(s.Metrics()) })
}

// collectV14SeriesWith is collectV14Series with a pluggable scrape (in-process text or HTTP body).
func collectV14SeriesWith(t *testing.T, scrape func(*Server) string) map[string]struct{} {
	t.Helper()
	all := map[string]struct{}{}
	add := func(s *Server) {
		for k := range parseSeries(scrape(s)) {
			all[k] = struct{}{}
		}
	}

	// Stateful traffic: hello, failed and successful login, objects, poll, logout.
	{
		s, addr := metricsServer(t, strictAuthCfg(), fault.FaultProfile{})
		c := dialServer(t, addr)
		roundTrip(t, c, helloFrame())
		roundTrip(t, c, domCheck("a.example", "M-0"))
		roundTrip(t, c, domLogin("reg-a", "wrong", "", "M-1"))
		roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "M-2"))
		roundTrip(t, c, domCheck("a.example", "M-3"))
		roundTrip(t, c, validContact(testRegistrant, "M-4"))
		roundTrip(t, c, hostCreate("ns1.a.example", "M-5", "192.0.2.1"))
		roundTrip(t, c, domCreateNS("a.example", "M-6", "ns1.a.example"))
		roundTrip(t, c, pollFrame("req", "", "M-7"))
		roundTrip(t, c, logoutFrame("M-8"))
		add(s)
	}
	// Stateless traffic, including an unparseable frame (command "other").
	{
		s, addr := metricsServer(t, Config{Mode: ModeStateless}, fault.FaultProfile{})
		c := dialServer(t, addr)
		roundTrip(t, c, helloFrame())
		roundTrip(t, c, domCheck("a.example", "M-1"))
		roundTrip(t, c, "garbage not xml")
		add(s)
	}
	// Fault kinds.
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{LoginMode: "always"})
		roundTrip(t, dialServer(t, addr), loginAs("u", "p", "F-1"))
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{LoginMode: "hang"})
		c := dialServer(t, addr)
		writeFrameString(t, c, loginAs("u", "p", "F-1"))
		waitMetric(t, s, `epp_mock_faults_total{kind="login_hang"} 1`)
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{LoginMode: "disconnect"})
		c := dialServer(t, addr)
		writeFrameString(t, c, loginAs("u", "p", "F-1"))
		waitMetric(t, s, `epp_mock_faults_total{kind="login_disconnect"} 1`)
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{DisconnectAfter: 1})
		c := loggedInConn(t, addr)
		roundTrip(t, c, domCheck("a.example", "F-1"))
		writeFrameString(t, c, domCheck("a.example", "F-2"))
		waitMetric(t, s, `epp_mock_faults_total{kind="command_disconnect"} 1`)
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{ResponseDelay: "5ms"})
		roundTrip(t, loggedInConn(t, addr), domCheck("a.example", "F-1"))
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{MalformedFrame: "garbage"})
		c := dialServer(t, addr)
		roundTrip(t, c, loginAs("u", "p", "F-1"))
		roundTrip(t, c, domCheck("a.example", "F-2"))
		roundTrip(t, c, domCheck("a.example", "F-3"))
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{FaultMismatch: "domain:create"})
		c := loggedInConn(t, addr)
		roundTrip(t, c, objCmd("domain", "create", objBody("domain", "create"), "F-1"))
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{DisconnectAt: "pre-greeting"})
		dialRaw(t, addr)
		waitMetric(t, s, `epp_mock_faults_total{kind="connect_disconnect"} 1`)
		add(s)
	}
	{
		s, addr := metricsServer(t, Config{}, fault.FaultProfile{DisconnectAt: "post-greeting"})
		dialRaw(t, addr)
		waitMetric(t, s, `epp_mock_faults_total{kind="greeting_disconnect"} 1`)
		add(s)
	}
	// Replay hit and miss.
	{
		cfg := replayCfg(replayRec(replayDomEx("a.example", "1000", replayDomInfoData("a.example"))))
		s, addr := metricsServer(t, cfg, fault.FaultProfile{})
		c := loggedInConn(t, addr)
		roundTrip(t, c, domInfo("a.example", "", "", "R-1"))
		roundTrip(t, c, domInfo("b.example", "", "", "R-2"))
		add(s)
	}
	return all
}

func writeFrameString(t *testing.T, c net.Conn, payload string) {
	t.Helper()
	// roundTrip reads a reply; faults here intentionally produce none, so write only.
	require.NoError(t, frame.WriteFrame(c, []byte(payload)))
}

func TestMetricsSeriesV14(t *testing.T) {
	current := collectV14Series(t)

	if *updateV14Compat {
		var b strings.Builder
		for _, k := range sortedKeys(current) {
			// Incidental validation outcomes of the scripted traffic are not part of the contract.
			if strings.Contains(k, `code="unparsed"`) || strings.Contains(k, `code="2306"`) {
				continue
			}
			b.WriteString(k + "\n")
		}
		require.NoError(t, os.WriteFile(v14SeriesPath, []byte(b.String()), 0o644)) //nolint:gosec // test fixture
		return
	}

	raw, err := os.ReadFile(v14SeriesPath) //nolint:gosec // fixed testdata path
	require.NoError(t, err)
	snapshot := map[string]struct{}{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		snapshot[l] = struct{}{}
	}
	require.NotEmpty(t, snapshot)

	t.Run("snapshot_present", func(t *testing.T) {
		assert.Empty(t, missingSeries(snapshot, current))
	})
	t.Run("missing_identity_fails", func(t *testing.T) {
		cp := map[string]struct{}{}
		for k := range current {
			cp[k] = struct{}{}
		}
		delete(cp, `epp_mock_logins_total{result="ok"}`)
		assert.NotEmpty(t, missingSeries(snapshot, cp))
	})
	t.Run("renamed_label_fails", func(t *testing.T) {
		cp := map[string]struct{}{}
		for k := range current {
			cp[strings.Replace(k, `{code=`, `{status=`, 1)] = struct{}{}
		}
		assert.NotEmpty(t, missingSeries(snapshot, cp))
	})
	t.Run("extra_series_passes", func(t *testing.T) {
		cp := map[string]struct{}{`epp_mock_new_thing_total{x="y"}`: {}, "# TYPE epp_mock_new_thing_total counter": {}}
		for k := range current {
			cp[k] = struct{}{}
		}
		assert.Empty(t, missingSeries(snapshot, cp))
	})
}
