// Package rrimetrics is a dependency-free Prometheus text exposition (format 0.0.4) for the stateful RRI
// simulator. It is hand-written because cmd/mock-rri-server must not link prometheus.
package rrimetrics

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// latencyBuckets are the upper bounds in seconds; they are copied from the EPP mock
// (internal/eppsim/metrics.LatencyBuckets) so both mocks share one histogram shape. +Inf is implicit.
var latencyBuckets = []float64{0.00005, 0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

var actions = map[string]bool{
	"login": true, "logout": true, "check": true, "info": true, "create": true, "update": true,
	"chholder": true, "delete": true, "restore": true, "transit": true, "create-authinfo1": true,
	"create-authinfo2": true, "chprov": true, "queue-read": true, "queue-delete": true,
}

type key struct{ action, result string }

type hist struct {
	buckets []uint64 // per-bucket (non-cumulative); last slot is +Inf
	count   uint64
	sum     float64
}

// Metrics is the RRI metrics registry; it is safe for concurrent use.
type Metrics struct {
	version string

	mu          sync.Mutex
	connections uint64
	sessions    int64
	loginOK     uint64
	loginFail   uint64
	commands    map[key]uint64
	lat         map[key]*hist
	domains     int
	queueDepth  int
	clock       time.Time
}

// New returns an empty registry; version feeds rri_mock_build_info.
func New(version string) *Metrics {
	if version == "" {
		version = "dev"
	}
	return &Metrics{version: version, commands: map[key]uint64{}, lat: map[key]*hist{}}
}

// Connection counts one accepted connection.
func (m *Metrics) Connection() {
	m.mu.Lock()
	m.connections++
	m.mu.Unlock()
}

// SessionOpen increments the active session gauge.
func (m *Metrics) SessionOpen() {
	m.mu.Lock()
	m.sessions++
	m.mu.Unlock()
}

// SessionClose decrements the active session gauge.
func (m *Metrics) SessionClose() {
	m.mu.Lock()
	m.sessions--
	m.mu.Unlock()
}

// Login counts one login attempt.
func (m *Metrics) Login(ok bool) {
	m.mu.Lock()
	if ok {
		m.loginOK++
	} else {
		m.loginFail++
	}
	m.mu.Unlock()
}

func normAction(a string) string {
	a = strings.ToLower(strings.TrimSpace(a))
	if actions[a] {
		return a
	}
	return "other"
}

// Command records one handled command with its latency.
func (m *Metrics) Command(action string, success bool, d time.Duration) {
	k := key{normAction(action), "failed"}
	if success {
		k.result = "success"
	}
	sec := d.Seconds()
	idx := len(latencyBuckets)
	for i, ub := range latencyBuckets {
		if sec <= ub {
			idx = i
			break
		}
	}
	m.mu.Lock()
	m.commands[k]++
	h := m.lat[k]
	if h == nil {
		h = &hist{buckets: make([]uint64, len(latencyBuckets)+1)}
		m.lat[k] = h
	}
	h.buckets[idx]++
	h.count++
	h.sum += sec
	m.mu.Unlock()
}

// SetGauges stores the registry-derived gauges (refreshed on each scrape).
func (m *Metrics) SetGauges(domains, queueDepth int, clock time.Time) {
	m.mu.Lock()
	m.domains, m.queueDepth, m.clock = domains, queueDepth, clock
	m.mu.Unlock()
}

func sortedKeys[V any](mp map[key]V) []key {
	ks := make([]key, 0, len(mp))
	for k := range mp {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		if ks[i].action != ks[j].action {
			return ks[i].action < ks[j].action
		}
		return ks[i].result < ks[j].result
	})
	return ks
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(s)
}

func fl(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// Render writes the exposition text.
func (m *Metrics) Render(w io.Writer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	b.WriteString("# HELP rri_mock_build_info Build information.\n# TYPE rri_mock_build_info gauge\n")
	fmt.Fprintf(&b, "rri_mock_build_info{version=\"%s\"} 1\n", esc(m.version))
	b.WriteString("# HELP rri_mock_connections_total Accepted TCP connections.\n# TYPE rri_mock_connections_total counter\n")
	fmt.Fprintf(&b, "rri_mock_connections_total %d\n", m.connections)
	b.WriteString("# HELP rri_mock_sessions_active Open RRI sessions.\n# TYPE rri_mock_sessions_active gauge\n")
	fmt.Fprintf(&b, "rri_mock_sessions_active %d\n", m.sessions)
	b.WriteString("# HELP rri_mock_logins_total LOGIN attempts by result.\n# TYPE rri_mock_logins_total counter\n")
	fmt.Fprintf(&b, "rri_mock_logins_total{result=\"failure\"} %d\nrri_mock_logins_total{result=\"success\"} %d\n", m.loginFail, m.loginOK)
	b.WriteString("# HELP rri_mock_commands_total Handled commands by action and result.\n# TYPE rri_mock_commands_total counter\n")
	for _, k := range sortedKeys(m.commands) {
		fmt.Fprintf(&b, "rri_mock_commands_total{action=\"%s\",result=\"%s\"} %d\n", k.action, k.result, m.commands[k])
	}
	b.WriteString("# HELP rri_mock_command_duration_seconds Command handling latency.\n# TYPE rri_mock_command_duration_seconds histogram\n")
	for _, k := range sortedKeys(m.lat) {
		h := m.lat[k]
		var cum uint64
		for i, ub := range latencyBuckets {
			cum += h.buckets[i]
			fmt.Fprintf(&b, "rri_mock_command_duration_seconds_bucket{action=\"%s\",result=\"%s\",le=\"%s\"} %d\n", k.action, k.result, fl(ub), cum)
		}
		fmt.Fprintf(&b, "rri_mock_command_duration_seconds_bucket{action=\"%s\",result=\"%s\",le=\"+Inf\"} %d\n", k.action, k.result, h.count)
		fmt.Fprintf(&b, "rri_mock_command_duration_seconds_sum{action=\"%s\",result=\"%s\"} %s\n", k.action, k.result, fl(h.sum))
		fmt.Fprintf(&b, "rri_mock_command_duration_seconds_count{action=\"%s\",result=\"%s\"} %d\n", k.action, k.result, h.count)
	}
	b.WriteString("# HELP rri_mock_domains Domains in the registry.\n# TYPE rri_mock_domains gauge\n")
	fmt.Fprintf(&b, "rri_mock_domains %d\n", m.domains)
	b.WriteString("# HELP rri_mock_queue_depth Messages across all queues.\n# TYPE rri_mock_queue_depth gauge\n")
	fmt.Fprintf(&b, "rri_mock_queue_depth %d\n", m.queueDepth)
	b.WriteString("# HELP rri_mock_clock_seconds Simulated clock as Unix seconds.\n# TYPE rri_mock_clock_seconds gauge\n")
	var cs int64
	if !m.clock.IsZero() {
		cs = m.clock.Unix()
	}
	fmt.Fprintf(&b, "rri_mock_clock_seconds %d\n", cs)
	_, err := io.WriteString(w, b.String())
	return err //nolint:wrapcheck // writer error
}

// Handler serves the exposition text.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_ = m.Render(w) //nolint:errcheck // client write failure; nothing to do on a metrics scrape
	})
}

// Refresher is called by RefreshHandler before each render.
type Refresher func(m *Metrics)

// RefreshHandler is Handler preceded by a gauge refresh.
func (m *Metrics) RefreshHandler(refresh Refresher) http.Handler {
	h := m.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refresh != nil {
			refresh(m)
		}
		h.ServeHTTP(w, r)
	})
}
