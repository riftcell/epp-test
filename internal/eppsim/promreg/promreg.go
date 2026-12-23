// Package promreg serves the simulator metrics through a private Prometheus registry.
//
// It is imported by cmd/mock-epp-server only and must never be imported from pkg/** or from
// internal/eppsim, internal/eppsim/admin or internal/eppsim/metrics: it is the only package that
// links client_golang.
package promreg

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/riftcell/epp-test/internal/eppsim/metrics"
)

// NewHandler returns an http.Handler serving the Prometheus text format from a private registry.
func NewHandler(snap func() metrics.Snapshot) http.Handler {
	reg := prometheus.NewRegistry() // private: not DefaultRegisterer, no Go/process collectors
	reg.MustRegister(newCollector(snap))
	return promhttp.HandlerFor(reg, promhttp.HandlerOpts{}) // OpenMetrics stays off: classic 0.0.4 text
}

// collector exposes a metrics.Snapshot as const metrics, so the Snapshot stays the single source of truth.
// client_golang omits families with no samples, so a quiet server shows commands, faults and the latency
// histogram only after traffic.
type collector struct {
	snap func() metrics.Snapshot

	buildInfo, connections, sessions, logins, commands, faults, replay *prometheus.Desc
	objects, pollDepth, clock, latency, xsd                            *prometheus.Desc
}

func newCollector(snap func() metrics.Snapshot) *collector {
	d := func(name, help string, labels ...string) *prometheus.Desc {
		return prometheus.NewDesc(name, help, labels, nil)
	}
	return &collector{
		snap:        snap,
		buildInfo:   d("epp_mock_build_info", "Build information", "version"),
		connections: d("epp_mock_connections_total", "Total accepted client connections"),
		sessions:    d("epp_mock_sessions_active", "Currently open client connections"),
		logins:      d("epp_mock_logins_total", "Total login attempts by result", "result"),
		commands:    d("epp_mock_commands_total", "Total commands by code and command", "code", "command"),
		faults:      d("epp_mock_faults_total", "Total injected faults by kind", "kind"),
		replay:      d("epp_mock_replay_total", "Total replay lookups by result", "result"),
		objects:     d("epp_mock_objects", "Stored objects by type", "type"),
		pollDepth:   d("epp_mock_poll_queue_depth", "Total queued poll messages"),
		clock:       d("epp_mock_clock_seconds", "Virtual clock as Unix seconds"),
		xsd:         d(metrics.XSDMetric, "Schema validation failures by direction and outcome", "direction", "outcome"),
		latency: d(metrics.LatencyMetric,
			"Command latency from frame read to response write, by command and result class", "command", "result_class"),
	}
}

func (c *collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{c.buildInfo, c.connections, c.sessions, c.logins, c.commands, c.faults,
		c.replay, c.objects, c.pollDepth, c.clock, c.latency, c.xsd} {
		ch <- d
	}
}

func (c *collector) Collect(ch chan<- prometheus.Metric) {
	s := c.snap()
	counter := func(d *prometheus.Desc, v uint64, lv ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.CounterValue, float64(v), lv...)
	}
	gauge := func(d *prometheus.Desc, v float64, lv ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, lv...)
	}
	gauge(c.buildInfo, 1, s.Version)
	counter(c.connections, s.Connections)
	gauge(c.sessions, float64(s.Gauges.Sessions))
	st := s.Gauges.State
	if st != nil {
		counter(c.logins, s.LoginFailed, "failed")
		counter(c.logins, s.LoginOK, "ok")
	}
	for _, cc := range s.Commands {
		counter(c.commands, cc.N, cc.Code, cc.Command)
	}
	for _, f := range s.Faults {
		counter(c.faults, f.N, f.Kind)
	}
	counter(c.replay, s.ReplayHit, "hit")
	counter(c.replay, s.ReplayMiss, "miss")
	if st != nil {
		gauge(c.objects, float64(st.Contacts), "contact")
		gauge(c.objects, float64(st.Domains), "domain")
		gauge(c.objects, float64(st.Hosts), "host")
		gauge(c.pollDepth, float64(st.PollDepth))
		gauge(c.clock, float64(st.ClockUnix))
	}
	for _, x := range s.XSD {
		counter(c.xsd, x.N, x.Direction, x.Outcome)
	}
	for _, l := range s.Latency {
		buckets := make(map[float64]uint64, len(metrics.LatencyBuckets))
		for i, ub := range metrics.LatencyBuckets {
			buckets[ub] = l.Cumulative[i]
		}
		ch <- prometheus.MustNewConstHistogram(c.latency, l.Count, l.Sum, buckets, l.Command, l.ResultClass)
	}
}
