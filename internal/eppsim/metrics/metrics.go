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
}

// New returns an empty Set; version "" becomes "unknown".
func New(version string) *Set {
	if version == "" {
		version = "unknown"
	}
	return &Set{version: version, commands: map[string]uint64{}, faults: map[string]uint64{}}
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
	if s == nil {
		s = New("")
	}
	s.mu.Lock()
	version, conns, lok, lfail, rh, rm := s.version, s.connections, s.loginOK, s.loginFailed, s.replayHit, s.replayMiss
	cmds := make(map[string]uint64, len(s.commands))
	for k, v := range s.commands {
		cmds[k] = v
	}
	faults := make(map[string]uint64, len(s.faults))
	for k, v := range s.faults {
		faults[k] = v
	}
	s.mu.Unlock()

	var b bytes.Buffer
	header(&b, "epp_mock_build_info", "Build information", "gauge")
	sample(&b, "epp_mock_build_info", `version="`+escapeLabel(version)+`"`, "1")
	header(&b, "epp_mock_connections_total", "Total accepted client connections", "counter")
	sample(&b, "epp_mock_connections_total", "", num(conns))
	header(&b, "epp_mock_sessions_active", "Currently open client connections", "gauge")
	sample(&b, "epp_mock_sessions_active", "", strconv.Itoa(g.Sessions))
	if g.State != nil {
		header(&b, "epp_mock_logins_total", "Total login attempts by result", "counter")
		sample(&b, "epp_mock_logins_total", `result="failed"`, num(lfail))
		sample(&b, "epp_mock_logins_total", `result="ok"`, num(lok))
	}
	header(&b, "epp_mock_commands_total", "Total commands by code and command", "counter")
	for _, k := range sortedKeys(cmds) {
		sample(&b, "epp_mock_commands_total", k, num(cmds[k]))
	}
	header(&b, "epp_mock_faults_total", "Total injected faults by kind", "counter")
	for _, k := range sortedKeys(faults) {
		sample(&b, "epp_mock_faults_total", k, num(faults[k]))
	}
	header(&b, "epp_mock_replay_total", "Total replay lookups by result", "counter")
	sample(&b, "epp_mock_replay_total", `result="hit"`, num(rh))
	sample(&b, "epp_mock_replay_total", `result="miss"`, num(rm))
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
	return b.Bytes()
}
