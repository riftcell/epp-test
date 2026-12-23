package eppsim

import (
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/healthprobe"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

// handleConn serves one client. The configured max frame bounds the payload of every inbound
// frame; a larger or malformed header is logged and the connection closed.
func (s *Server) handleConn(conn net.Conn) {
	defer conn.Close() //nolint:errcheck // best-effort close in defer; connection teardown on exit, see CONVENTIONS.md §3
	rec := s.recFor(conn)

	// Complete a TLS handshake eagerly so a health probe (marker SNI) is closed before it is counted,
	// recorded or given a fault sequence number. connect_delay therefore follows the handshake.
	if tlsConn, ok := conn.(*tls.Conn); ok {
		if err := tlsConn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return
		}
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		if err := tlsConn.SetDeadline(time.Time{}); err != nil {
			return
		}
		if tlsConn.ConnectionState().ServerName == healthprobe.ProbeServerName {
			return
		}
	}

	var tc *tapConn
	if s.cfg.Record != nil {
		tc = &tapConn{Conn: conn, s: s}
		conn = tc
	}

	oc := &obsConn{Conn: conn}
	conn = oc
	s.metrics.Connection()

	p := s.faultProf.Load()
	seq := s.faultSeq.Add(1)
	engine := fault.NewFaultEngine(*p, fault.WithSeed(s.cfg.RandSeed, seq))
	if s.engineHook != nil {
		s.engineHook(seq, engine)
	}
	s.refreshSplit(conn, engine)
	sess := newSession()
	sess.rec = rec

	// Step 1: Connect delay + pre-greeting disconnect (D-05, D-04).
	if action, _ := engine.OnConnect(conn); action == fault.ActionDisconnect { //nolint:errcheck // OnConnect never returns a non-nil error; conn parameter is unused in current impl
		s.metrics.Fault("connect_disconnect")
		return
	}

	// Step 2: Send EPP greeting — server always speaks first (RFC 5730 §2).
	g := greeting()
	if s.cfg.Mode == ModeStateful {
		g = s.statefulGreeting()
	}
	s.checkResponse(g, srcGenerated, true)
	if err := s.writeFrame(conn, g); err != nil {
		s.logf("mock-epp-server: write greeting: %v", err)
		return
	}

	// Step 3: Post-greeting disconnect (D-04).
	if engine.AfterGreeting() == fault.ActionDisconnect {
		s.metrics.Fault("greeting_disconnect")
		return
	}

	for {
		if !s.setReadDeadline(conn) {
			return
		}
		body, err := frame.ReadFrameLimit(conn, s.maxFrame())
		if err != nil {
			if isTimeout(err) {
				s.logf("mock-epp-server: %s: idle timeout, closing connection", conn.RemoteAddr())
			} else if !isQuietReadError(err) {
				s.logf("mock-epp-server: %s: closing connection: %v", conn.RemoteAddr(), err)
			}
			return
		}
		frameRead := time.Now()
		xmlStr := string(body)
		oc.src, oc.reqSchemaValid = srcGenerated, true
		oc.reqRes = nil
		if s.xsdEnabled() || s.requestsChecked() {
			if r := s.requestResult(conn, xmlStr); r != nil {
				oc.reqSchemaValid = r.OK()
			}
		}
		if tc != nil {
			tc.begin(body)
		}

		// Structural guards: reject with 2001 and keep the connection. Guard responses
		// bypass the fault engine so they never touch its counters.
		res := command.Parse(body)
		setLabel(conn, res.Name, frameRead)
		if res.Guard != command.GuardNone {
			if s.cfg.Mode == ModeStateful {
				if !s.statefulGuard(conn, sess, res, xmlStr) {
					return
				}
				if tc != nil {
					s.tapRecord(tc)
				}
				continue
			}
			s.logf("epp <- rejected frame (%s)", res.Guard)
			guardResp := s.buildResp(2001, "Command syntax error", echoCltrid(xmlStr))
			s.checkConn(conn, guardResp)
			if err := s.writeFrame(conn, guardResp); err != nil {
				s.logf("mock-epp-server: write guard response: %v", err)
				return
			}
			if tc != nil {
				s.tapRecord(tc)
			}
			continue
		}

		// XSD request validation sits after the structural guards and before the fault engine (D-07).
		if handled, closeConn := s.validateRequest(conn, sess, res, xmlStr); handled {
			if tc != nil {
				s.tapRecord(tc)
			}
			if closeConn {
				return
			}
			continue
		}

		var keep bool
		if s.cfg.Mode == ModeStateful {
			keep = s.serveStateful(conn, engine, sess, res, xmlStr)
		} else if res.Legacy {
			keep = s.serveLegacy(conn, engine, xmlStr)
		} else {
			keep = s.serveClassified(conn, engine, res, xmlStr)
		}
		if tc != nil {
			s.tapRecord(tc)
		}
		if !keep {
			return
		}
	}
}

// setReadDeadline arms an absolute per-frame read deadline, so "idle" means no complete frame
// within IdleTimeout. It returns false (after logging) when the deadline cannot be set.
func (s *Server) setReadDeadline(conn net.Conn) bool {
	if s.cfg.Limits.IdleTimeout <= 0 {
		return true
	}
	if err := conn.SetReadDeadline(time.Now().Add(s.cfg.Limits.IdleTimeout)); err != nil {
		s.logf("mock-epp-server: SetReadDeadline: %v", err)
		return false
	}
	return true
}

func (s *Server) setWriteDeadline(conn net.Conn) bool {
	if s.cfg.Limits.IdleTimeout <= 0 {
		return true
	}
	if err := conn.SetWriteDeadline(time.Now().Add(s.cfg.Limits.IdleTimeout)); err != nil {
		s.logf("mock-epp-server: SetWriteDeadline: %v", err)
		return false
	}
	return true
}

// writeFrame writes one frame under the idle write deadline.
func (s *Server) writeFrame(conn net.Conn, b []byte) error {
	if !s.setWriteDeadline(conn) {
		return errors.New("set write deadline")
	}
	var split *fault.SplitSpec
	var obsLabel, obsCode string
	var obsStart time.Time
	if oc, ok := conn.(*obsConn); ok {
		if oc.label != "" {
			code := resultCode(b)
			if oc.label == "hello" && code == "unparsed" {
				code = "1000" // the greeting answers hello and carries no <result>
			}
			s.metrics.Command(oc.label, code)
			obsLabel, obsCode, obsStart = oc.label, code, oc.start
			oc.label = ""
		}
		conn = oc.Conn
		split = oc.split
	}
	if tc, ok := conn.(*tapConn); ok {
		tc.capture(b)
	}
	if split != nil {
		s.metrics.Fault("split_writes")
		var rearm func() error
		if s.cfg.Limits.IdleTimeout > 0 {
			rearm = func() error { return conn.SetWriteDeadline(time.Now().Add(s.cfg.Limits.IdleTimeout)) }
		}
		err := fault.SplitWriteFunc(conn, frame.Encode(b), *split, rearm)
		s.observeLatency(err, obsLabel, obsCode, obsStart)
		return err //nolint:wrapcheck // callers log the error and close
	}
	err := frame.WriteFrame(conn, b)
	s.observeLatency(err, obsLabel, obsCode, obsStart)
	return err //nolint:wrapcheck // callers log the error and close; wrapping adds nothing
}

// observeLatency records the command latency (frame read to end of response write) after a successful write.
func (s *Server) observeLatency(err error, label, code string, start time.Time) {
	if err == nil && label != "" && !start.IsZero() {
		s.metrics.Observe(label, code, time.Since(start))
	}
}

// namesExceeded reports whether a check carries more targets than the configured cap.
func (s *Server) namesExceeded(n int) bool {
	return s.cfg.Limits.MaxCheckNames > 0 && n > s.cfg.Limits.MaxCheckNames
}

func (s *Server) rejectNames(conn net.Conn, engine *fault.FaultEngine, xmlStr string, n int) bool {
	s.logf("epp <- %s rejected: %d names exceeds max check names %d", "check", n, s.cfg.Limits.MaxCheckNames)
	return s.writeOpResponse(conn, engine, s.buildResp(2306, "Parameter value policy error", echoCltrid(xmlStr)))
}

// serveLogin handles a login frame through the fault engine (D-03). It returns false when the
// connection must close.
func (s *Server) serveLogin(conn net.Conn, engine *fault.FaultEngine, xmlStr string) bool {
	s.logf("epp <- login")
	engine.SetLogin(loginClID(xmlStr))
	s.refreshSplit(conn, engine)
	if d := engine.LoginDelay(); d > 0 {
		s.metrics.Fault("login_delay")
		time.Sleep(d)
	}
	action, _ := engine.OnLoginAttempt(conn) //nolint:errcheck // OnLoginAttempt never returns a non-nil error; conn parameter is unused in current impl
	switch action {
	case fault.ActionHang:
		// Do not respond; the client's read deadline governs when the hang ends.
		s.metrics.Fault("login_hang")
		return true
	case fault.ActionDisconnect:
		s.metrics.Fault("login_disconnect")
		return false
	case fault.ActionDeny:
		s.metrics.Fault("login_deny")
		resp := s.buildResp(2200, "Authentication error; server closing connection", echoCltrid(xmlStr))
		s.checkConn(conn, resp)
		if err := s.writeFrame(conn, resp); err != nil {
			s.logf("mock-epp-server: write login-deny: %v", err)
			return false
		}
		return true
	default: // ActionAllow
		okResp := s.resp1000(echoCltrid(xmlStr))
		s.checkConn(conn, okResp)
		if err := s.writeFrame(conn, okResp); err != nil {
			s.logf("mock-epp-server: write login-ok: %v", err)
			return false
		}
		return true
	}
}

// serveLogout responds 1500 and always ends the session (RFC 5730).
func (s *Server) serveLogout(conn net.Conn, xmlStr string) bool {
	s.logf("epp <- logout")
	outResp := s.resp1500(echoCltrid(xmlStr))
	s.checkConn(conn, outResp)
	if err := s.writeFrame(conn, outResp); err != nil {
		s.logf("mock-epp-server: write logout: %v", err)
	}
	return false
}

// writeOpResponse applies the malformed-frame fault (D-07, EPP-only) and writes resp.
// For length_overflow ApplyResponseFault writes directly to conn and returns ActionDisconnect.
func (s *Server) writeOpResponse(conn net.Conn, engine *fault.FaultEngine, resp []byte) bool {
	if !s.setWriteDeadline(conn) {
		return false
	}
	orig := resp
	s.checkConn(conn, orig) // before the fault engine can mutate the bytes
	resp, writeAction := engine.ApplyResponseFault(conn, resp)
	if writeAction == fault.ActionDisconnect {
		s.metrics.Fault("malformed_frame")
		return false
	}
	if !bytes.Equal(orig, resp) {
		s.metrics.Fault("malformed_frame")
	}
	if err := s.writeFrame(conn, resp); err != nil {
		s.logf("mock-epp-server: write response: %v", err)
		return false
	}
	return true
}

// preOp runs the fault engine for one operation and sleeps any delay. It returns the action and
// false when the connection must close.
func (s *Server) preOp(engine *fault.FaultEngine, name, xmlStr string) (fault.FaultAction, bool) {
	action, delay := engine.OnCommand(name, xmlStr)
	if delay > 0 {
		s.metrics.Fault("delay")
		time.Sleep(delay)
	}
	if action == fault.ActionDisconnect {
		s.metrics.Fault("command_disconnect")
	}
	return action, action != fault.ActionDisconnect
}

// serveLegacy is the exact v1.2.2 substring dispatch, used for frames the classifier cannot resolve.
func (s *Server) serveLegacy(conn net.Conn, engine *fault.FaultEngine, xmlStr string) bool {
	if loginRe.MatchString(xmlStr) {
		return s.serveLogin(conn, engine, xmlStr)
	}
	if logoutRe.MatchString(xmlStr) {
		return s.serveLogout(conn, xmlStr)
	}
	opAction, ok := s.preOp(engine, "", xmlStr)
	if !ok {
		return false
	}
	if !helloRe.MatchString(xmlStr) && strings.Contains(xmlStr, "domain:check") {
		if n := strings.Count(xmlStr, "</domain:name>"); s.namesExceeded(n) {
			return s.rejectNames(conn, engine, xmlStr, n)
		}
	}

	var resp []byte
	if opAction == fault.ActionMismatch {
		s.metrics.Fault("mismatch")
		switch {
		case strings.Contains(xmlStr, "domain:create"):
			s.logf("epp <- domain:create (mismatch)")
			resp = s.domainMismatchCreDataResp(echoCltrid(xmlStr))
		case strings.Contains(xmlStr, "contact:create"):
			s.logf("epp <- contact:create (mismatch)")
			resp = s.contactMismatchCreDataResp(echoCltrid(xmlStr))
		default:
			resp = s.resp1000(echoCltrid(xmlStr))
		}
	} else {
		resp = s.legacyResponse(xmlStr)
	}
	return s.writeOpResponse(conn, engine, resp)
}

func (s *Server) legacyResponse(xmlStr string) []byte {
	type handler struct {
		needle  string
		match   func(string) bool
		builder func(string) []byte
	}
	contains := func(needle string) func(string) bool {
		return func(x string) bool { return strings.Contains(x, needle) }
	}
	ok := func(x string) []byte { return s.resp1000(echoCltrid(x)) }
	handlers := []handler{
		{"hello", helloRe.MatchString, func(string) []byte { return greeting() }},
		{"domain:check", contains("domain:check"), s.domainCheckResp},
		{"domain:", contains("domain:"), ok},
		{"contact:", contains("contact:"), ok},
		{"host:", contains("host:"), ok},
	}
	for _, h := range handlers {
		if h.match(xmlStr) {
			s.logf("epp <- %s", h.needle)
			return h.builder(xmlStr)
		}
	}
	s.logf("epp <- unknown command")
	return s.resp2000()
}

// serveClassified dispatches on the namespace-URI classification, so prefixed, alternate-prefix
// and default-namespace forms behave identically.
func (s *Server) serveClassified(conn net.Conn, engine *fault.FaultEngine, res command.Result, xmlStr string) bool {
	switch res.Name {
	case "login":
		return s.serveLogin(conn, engine, xmlStr)
	case "logout":
		return s.serveLogout(conn, xmlStr)
	}

	// hello flows through the engine unnamed: it counts toward disconnect-after but is never
	// matched by command name.
	faultName := res.Name
	if faultName == "hello" {
		faultName = ""
	}
	opAction, ok := s.preOp(engine, faultName, xmlStr)
	if !ok {
		return false
	}
	if strings.HasSuffix(res.Name, ":check") && s.namesExceeded(res.Targets) {
		return s.rejectNames(conn, engine, xmlStr, res.Targets)
	}

	var resp []byte
	if opAction == fault.ActionMismatch {
		s.metrics.Fault("mismatch")
		switch res.Name {
		case "domain:create":
			s.logf("epp <- domain:create (mismatch)")
			resp = s.domainMismatchCreDataResp(echoCltrid(xmlStr))
		case "contact:create":
			s.logf("epp <- contact:create (mismatch)")
			resp = s.contactMismatchCreDataResp(echoCltrid(xmlStr))
		default:
			resp = s.resp1000(echoCltrid(xmlStr))
		}
	} else if fr, ok := s.statelessFixture(res); ok {
		resp = fr
		markSrc(conn, srcFixture)
	} else if s.replayStrict && command.IsCommandName(res.Name) {
		s.metrics.Replay(false)
		resp = s.buildResult(result.Spec{Code: result.CodeCommandFailed, Msg: s.logReplayMiss(res), ClTRID: res.ClTRID})
	} else {
		s.replayFallthrough(res)
		resp = s.classifiedResponse(res, xmlStr)
	}
	return s.writeOpResponse(conn, engine, resp)
}

func (s *Server) classifiedResponse(res command.Result, xmlStr string) []byte {
	switch {
	case res.Name == "hello":
		s.logf("epp <- hello")
		return greeting()
	case res.Name == "domain:check":
		s.logf("epp <- domain:check")
		if strings.Contains(xmlStr, "</domain:name>") {
			return s.domainCheckResp(xmlStr) // v1.2.2-exact for domain:-prefixed requests
		}
		return s.domainCheckRespDecoded(res.Names)
	case strings.HasPrefix(res.Name, "domain:"):
		s.logf("epp <- domain:")
		return s.resp1000(echoCltrid(xmlStr))
	case strings.HasPrefix(res.Name, "contact:"):
		s.logf("epp <- contact:")
		return s.resp1000(echoCltrid(xmlStr))
	case strings.HasPrefix(res.Name, "host:"):
		s.logf("epp <- host:")
		return s.resp1000(echoCltrid(xmlStr))
	}
	s.logf("epp <- unknown command")
	return s.resp2000()
}

// isQuietReadError reports whether a frame read error is an ordinary
// disconnect or timeout that should not be logged.
func isQuietReadError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	return isTimeout(err)
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

var loginClIDRe = regexp.MustCompile(`<(?:[A-Za-z0-9_]+:)?clID>([^<]*)</(?:[A-Za-z0-9_]+:)?clID>`)

// loginClID extracts the clID of a login frame, or "" when absent.
func loginClID(xmlStr string) string {
	m := loginClIDRe.FindStringSubmatch(xmlStr)
	if m == nil {
		return ""
	}
	return decodeRawText(m[1])
}

// refreshSplit stores the engine's current split_writes spec on the connection's obsConn. A spec scoped
// by logins therefore applies only after the login is known; the greeting is split only when unscoped.
func (s *Server) refreshSplit(conn net.Conn, engine *fault.FaultEngine) {
	oc, ok := conn.(*obsConn)
	if !ok {
		return
	}
	if spec, on := engine.SplitSpec(); on {
		oc.split = &spec
		return
	}
	oc.split = nil
}
