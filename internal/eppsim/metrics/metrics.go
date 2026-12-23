// Package metrics is a minimal hand-written Prometheus text exposition (format 0.0.4) for the EPP simulator.
// Labels come only from sanitized enumerations (command names, result codes, fault kinds), never from client
// input verbatim, so cardinality is bounded.
package metrics

import (
	"bytes"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ContentType is the Prometheus text exposition content type.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// FaultKinds lists the accepted fault counter kinds; anything else is recorded as "other".
var FaultKinds = []string{"connect_disconnect", "greeting_disconnect", "login_deny", "login_hang", "login_disconnect", "command_disconnect", "mismatch", "delay", "malformed_frame"}

var (
	cmdRe  = regexp.MustCompile(`^[a-z]{1,16}(:[a-z]{1,16})?$`)
	codeRe = regexp.MustCompile(`^[12][0-9]{3}$`)
)

// Set holds the counters. It is guarded by a leaf mutex; no method calls out while holding it.
type Set struct {
	mu          sync.Mutex
	version     string
	connections uint64
	loginOK     uint64
	loginFailed uint64
	replayHit   uint64
	replayMiss  uint64
	commands    map[string]uint64
	faults      map[string]uint64
	lat         map[latKey]*hist
	xsdOn       bool
	xsd         map[string]uint64
}

type latKey struct{ cmd, class string }

type hist struct {
	counts [17]uint64 // non-cumulative; index 16 is overflow (+Inf only)
	sum    float64
	count  uint64
}

// New returns an empty Set; version "" becomes "unknown".
func New(version string) *Set {
	if version == "" {
		version = "unknown"
	}
	return &Set{version: version, commands: map[string]uint64{}, faults: map[string]uint64{}, lat: map[latKey]*hist{}}
}

// Connection counts an accepted connection.
func (s *Set) Connection() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.connections++
	s.mu.Unlock()
}

// Command counts a handled command with its result code; unknown shapes are sanitized.
func (s *Set) Command(cmd, code string) {
	if s == nil {
		return
	}
	if !cmdRe.MatchString(cmd) {
		cmd = "other"
	}
	if !codeRe.MatchString(code) {
		code = "unparsed"
	}
	key := `code="` + code + `",command="` + cmd + `"`
	s.mu.Lock()
	s.commands[key]++
	s.mu.Unlock()
}

// Login counts a login attempt.
func (s *Set) Login(ok bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if ok {
		s.loginOK++
	} else {
		s.loginFailed++
	}
	s.mu.Unlock()
}

// Fault counts an injected fault of the given kind.
func (s *Set) Fault(kind string) {
	if s == nil {
		return
	}
	known := false
	for _, k := range FaultKinds {
		if k == kind {
			known = true
			break
		}
	}
	if !known {
		kind = "other"
	}
	s.mu.Lock()
	s.faults[`kind="`+kind+`"`]++
	s.mu.Unlock()
}

// Replay counts a replay lookup.
func (s *Set) Replay(hit bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if hit {
		s.replayHit++
	} else {
		s.replayMiss++
	}
	s.mu.Unlock()
}

// LatencyMetric is the histogram family name; the collector, renderer and parsers share it.
const LatencyMetric = "epp_mock_command_duration_seconds"

// Result-class label values (D-01). The label key is "result_class".
const (
	ClassOK          = "ok"
	ClassClientError = "client_error"
	ClassServerError = "server_error"
)

// LatencyBuckets are the fixed upper bounds in seconds (D-02); +Inf is implicit.
var LatencyBuckets = []float64{0.00005, 0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

// ResultClass maps a four-digit EPP code to its class: 1000-1999 ok, 2000-2499 client_error, 2500-2599 server_error.
// Anything else (including "unparsed") reports false and is not observed.
func ResultClass(code string) (string, bool) {
	n, err := strconv.Atoi(code)
	if err != nil {
		return "", false
	}
	switch {
	case n >= 1000 && n <= 1999:
		return ClassOK, true
	case n >= 2000 && n <= 2499:
		return ClassClientError, true
	case n >= 2500 && n <= 2599:
		return ClassServerError, true
	}
	return "", false
}

// Observe records one command latency. hello is never observed (D-04); unparsed and out-of-range codes are
// skipped because they have no result class.
func (s *Set) Observe(cmd, code string, d time.Duration) {
	if s == nil || cmd == "hello" {
		return
	}
	class, ok := ResultClass(code)
	if !ok {
		return
	}
	if !cmdRe.MatchString(cmd) {
		cmd = "other"
	}
	sec := d.Seconds()
	if sec < 0 {
		sec = 0
	}
	idx := len(LatencyBuckets)
	for i, ub := range LatencyBuckets {
		if sec <= ub {
			idx = i
			break
		}
	}
	k := latKey{cmd, class}
	s.mu.Lock()
	h := s.lat[k]
	if h == nil {
		h = &hist{}
		s.lat[k] = h
	}
	h.counts[idx]++
	h.sum += sec
	h.count++
	s.mu.Unlock()
}

// LatencySeries is one histogram series; Cumulative[i] counts observations <= LatencyBuckets[i].
type LatencySeries struct {
	Command, ResultClass string
	Cumulative           []uint64
	Count                uint64
	Sum                  float64
}

// CommandCount is one commands_total series.
type CommandCount struct {
	Command, Code string
	N             uint64
}

// FaultCount is one faults_total series.
type FaultCount struct {
	Kind string
	N    uint64
}

// Snapshot is a plain-data copy of a Set, read by the renderer and the client_golang collector.
type Snapshot struct {
	Version                                                  string
	Connections, LoginOK, LoginFailed, ReplayHit, ReplayMiss uint64
	Commands                                                 []CommandCount
	Faults                                                   []FaultCount
	Latency                                                  []LatencySeries
	Gauges                                                   Gauges
	// XSD lists the schema-failure series in fixed order; nil unless schema checks were enabled.
	XSD []XSDCount
}

func labelValue(key, name string) string {
	i := strings.Index(key, name+`="`)
	if i < 0 {
		return ""
	}
	rest := key[i+len(name)+2:]
	if j := strings.IndexByte(rest, '"'); j >= 0 {
		return rest[:j]
	}
	return rest
}

// Snapshot copies the counters under one lock acquisition; the result shares no memory with the Set.
func (s *Set) Snapshot(g Gauges) Snapshot {
	if s == nil {
		s = New("")
	}
	s.mu.Lock()
	snap := Snapshot{Version: s.version, Connections: s.connections, LoginOK: s.loginOK, LoginFailed: s.loginFailed,
		ReplayHit: s.replayHit, ReplayMiss: s.replayMiss, Gauges: g}
	cmds := make(map[string]uint64, len(s.commands))
	for k, v := range s.commands {
		cmds[k] = v
	}
	faults := make(map[string]uint64, len(s.faults))
	for k, v := range s.faults {
		faults[k] = v
	}
	lat := make(map[latKey]hist, len(s.lat))
	for k, h := range s.lat {
		lat[k] = *h
	}
	xsdOn := s.xsdOn
	xsdVals := make(map[string]uint64, len(s.xsd))
	for k, v := range s.xsd {
		xsdVals[k] = v
	}
	s.mu.Unlock()

	if xsdOn {
		for _, d := range []string{"request", "response"} {
			for _, o := range []string{"warn", "reject", "logged"} {
				snap.XSD = append(snap.XSD, XSDCount{Direction: d, Outcome: o, N: xsdVals[`direction="`+d+`",outcome="`+o+`"`]})
			}
		}
	}

	for _, k := range sortedKeys(cmds) {
		snap.Commands = append(snap.Commands, CommandCount{Command: labelValue(k, "command"), Code: labelValue(k, "code"), N: cmds[k]})
	}
	for _, k := range sortedKeys(faults) {
		snap.Faults = append(snap.Faults, FaultCount{Kind: labelValue(k, "kind"), N: faults[k]})
	}
	for k, h := range lat {
		cum := make([]uint64, len(LatencyBuckets))
		var run uint64
		for i := range LatencyBuckets {
			run += h.counts[i]
			cum[i] = run
		}
		snap.Latency = append(snap.Latency, LatencySeries{Command: k.cmd, ResultClass: k.class, Cumulative: cum, Count: h.count, Sum: h.sum})
	}
	sort.Slice(snap.Latency, func(i, j int) bool {
		a, b := snap.Latency[i], snap.Latency[j]
		if a.Command != b.Command {
			return a.Command < b.Command
		}
		return a.ResultClass < b.ResultClass
	})
	return snap
}

// Gauges are the scrape-time values supplied by the server.
type Gauges struct {
	Sessions int
	State    *StateGauges // nil omits objects, poll depth and clock (stateless / connection scope)
}

// StateGauges are the registry-derived gauges.
type StateGauges struct {
	Domains, Contacts, Hosts, PollDepth int
	ClockUnix                           int64
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func escapeLabel(v string) string { return labelEscaper.Replace(v) }

func num(v uint64) string { return strconv.FormatFloat(float64(v), 'g', -1, 64) }

func header(b *bytes.Buffer, name, help, typ string) {
	b.WriteString("# HELP " + name + " " + help + "\n# TYPE " + name + " " + typ + "\n")
}

func sample(b *bytes.Buffer, name, labels, val string) {
	b.WriteString(name)
	if labels != "" {
		b.WriteString("{" + labels + "}")
	}
	b.WriteString(" " + val + "\n")
}

func sortedKeys(m map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Render produces the exposition text for the current counters and the supplied gauges.
func (s *Set) Render(g Gauges) []byte {
	snap := s.Snapshot(g)
	var b bytes.Buffer
	header(&b, "epp_mock_build_info", "Build information", "gauge")
	sample(&b, "epp_mock_build_info", `version="`+escapeLabel(snap.Version)+`"`, "1")
	header(&b, "epp_mock_connections_total", "Total accepted client connections", "counter")
	sample(&b, "epp_mock_connections_total", "", num(snap.Connections))
	header(&b, "epp_mock_sessions_active", "Currently open client connections", "gauge")
	sample(&b, "epp_mock_sessions_active", "", strconv.Itoa(g.Sessions))
	if g.State != nil {
		header(&b, "epp_mock_logins_total", "Total login attempts by result", "counter")
		sample(&b, "epp_mock_logins_total", `result="failed"`, num(snap.LoginFailed))
		sample(&b, "epp_mock_logins_total", `result="ok"`, num(snap.LoginOK))
	}
	header(&b, "epp_mock_commands_total", "Total commands by code and command", "counter")
	for _, c := range snap.Commands {
		sample(&b, "epp_mock_commands_total", `code="`+c.Code+`",command="`+c.Command+`"`, num(c.N))
	}
	header(&b, "epp_mock_faults_total", "Total injected faults by kind", "counter")
	for _, f := range snap.Faults {
		sample(&b, "epp_mock_faults_total", `kind="`+f.Kind+`"`, num(f.N))
	}
	header(&b, "epp_mock_replay_total", "Total replay lookups by result", "counter")
	sample(&b, "epp_mock_replay_total", `result="hit"`, num(snap.ReplayHit))
	sample(&b, "epp_mock_replay_total", `result="miss"`, num(snap.ReplayMiss))
	if st := g.State; st != nil {
		header(&b, "epp_mock_objects", "Stored objects by type", "gauge")
		sample(&b, "epp_mock_objects", `type="contact"`, strconv.Itoa(st.Contacts))
		sample(&b, "epp_mock_objects", `type="domain"`, strconv.Itoa(st.Domains))
		sample(&b, "epp_mock_objects", `type="host"`, strconv.Itoa(st.Hosts))
		header(&b, "epp_mock_poll_queue_depth", "Total queued poll messages", "gauge")
		sample(&b, "epp_mock_poll_queue_depth", "", strconv.Itoa(st.PollDepth))
		header(&b, "epp_mock_clock_seconds", "Virtual clock as Unix seconds", "gauge")
		sample(&b, "epp_mock_clock_seconds", "", strconv.FormatInt(st.ClockUnix, 10))
	}
	header(&b, LatencyMetric, "Command latency from frame read to response write, by command and result class", "histogram")
	for _, l := range snap.Latency {
		base := `command="` + l.Command + `",result_class="` + l.ResultClass + `"`
		for i, ub := range LatencyBuckets {
			sample(&b, LatencyMetric+"_bucket", base+`,le="`+strconv.FormatFloat(ub, 'g', -1, 64)+`"`, num(l.Cumulative[i]))
		}
		sample(&b, LatencyMetric+"_bucket", base+`,le="+Inf"`, num(l.Count))
		sample(&b, LatencyMetric+"_sum", base, strconv.FormatFloat(l.Sum, 'g', -1, 64))
		sample(&b, LatencyMetric+"_count", base, num(l.Count))
	}
	s.renderXSD(&b)
	return b.Bytes()
}
