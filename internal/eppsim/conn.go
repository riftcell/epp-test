package eppsim

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

// handleConn serves one client. The configured max frame bounds the payload of every inbound
// frame; a larger or malformed header is logged and the connection closed.
func (s *Server) handleConn(conn net.Conn) {
	defer conn.Close() //nolint:errcheck // best-effort close in defer; connection teardown on exit, see CONVENTIONS.md §3

	var tc *tapConn
	if s.cfg.Record != nil {
		tc = &tapConn{Conn: conn, s: s}
		conn = tc
	}

	oc := &obsConn{Conn: conn}
	conn = oc
	s.metrics.Connection()

	engine := fault.NewFaultEngine(s.cfg.Profile)
	sess := newSession()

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
	if err := s.writeFrame(conn, g); err != nil {
		log.Printf("mock-epp-server: write greeting: %v", err)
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
				log.Printf("mock-epp-server: %s: idle timeout, closing connection", conn.RemoteAddr())
			} else if !isQuietReadError(err) {
				log.Printf("mock-epp-server: %s: closing connection: %v", conn.RemoteAddr(), err)
			}
			return
		}
		xmlStr := string(body)
		if tc != nil {
			tc.begin(body)
		}

		// Structural guards: reject with 2001 and keep the connection. Guard responses
		// bypass the fault engine so they never touch its counters.
		res := command.Parse(body)
		setLabel(conn, res.Name)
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
			log.Printf("epp <- rejected frame (%s)", res.Guard)
			if err := s.writeFrame(conn, s.buildResp(2001, "Command syntax error", echoCltrid(xmlStr))); err != nil {
				log.Printf("mock-epp-server: write guard response: %v", err)
				return
			}
			if tc != nil {
				s.tapRecord(tc)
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
		log.Printf("mock-epp-server: SetReadDeadline: %v", err)
		return false
	}
	return true
}

func (s *Server) setWriteDeadline(conn net.Conn) bool {
	if s.cfg.Limits.IdleTimeout <= 0 {
		return true
	}
	if err := conn.SetWriteDeadline(time.Now().Add(s.cfg.Limits.IdleTimeout)); err != nil {
		log.Printf("mock-epp-server: SetWriteDeadline: %v", err)
		return false
	}
	return true
}

// writeFrame writes one frame under the idle write deadline.
func (s *Server) writeFrame(conn net.Conn, b []byte) error {
	if !s.setWriteDeadline(conn) {
		return errors.New("set write deadline")
	}
	if oc, ok := conn.(*obsConn); ok {
		if oc.label != "" {
			code := resultCode(b)
			if oc.label == "hello" && code == "unparsed" {
				code = "1000" // the greeting answers hello and carries no <result>
			}
			s.metrics.Command(oc.label, code)
			oc.label = ""
		}
		conn = oc.Conn
	}
	if tc, ok := conn.(*tapConn); ok {
		tc.capture(b)
	}
	return frame.WriteFrame(conn, b) //nolint:wrapcheck // callers log the error and close; wrapping adds nothing
}

// namesExceeded reports whether a check carries more targets than the configured cap.
func (s *Server) namesExceeded(n int) bool {
	return s.cfg.Limits.MaxCheckNames > 0 && n > s.cfg.Limits.MaxCheckNames
}

func (s *Server) rejectNames(conn net.Conn, engine *fault.FaultEngine, xmlStr string, n int) bool {
	log.Printf("epp <- %s rejected: %d names exceeds max check names %d", "check", n, s.cfg.Limits.MaxCheckNames)
	return s.writeOpResponse(conn, engine, s.buildResp(2306, "Parameter value policy error", echoCltrid(xmlStr)))
}

// serveLogin handles a login frame through the fault engine (D-03). It returns false when the
// connection must close.
func (s *Server) serveLogin(conn net.Conn, engine *fault.FaultEngine, xmlStr string) bool {
	log.Printf("epp <- login")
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
		if err := s.writeFrame(conn, resp); err != nil {
			log.Printf("mock-epp-server: write login-deny: %v", err)
			return false
		}
		return true
	default: // ActionAllow
		if err := s.writeFrame(conn, s.resp1000(echoCltrid(xmlStr))); err != nil {
			log.Printf("mock-epp-server: write login-ok: %v", err)
			return false
		}
		return true
	}
}

// serveLogout responds 1500 and always ends the session (RFC 5730).
func (s *Server) serveLogout(conn net.Conn, xmlStr string) bool {
	log.Printf("epp <- logout")
	if err := s.writeFrame(conn, s.resp1500(echoCltrid(xmlStr))); err != nil {
		log.Printf("mock-epp-server: write logout: %v", err)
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
	resp, writeAction := engine.ApplyResponseFault(conn, resp)
	if writeAction == fault.ActionDisconnect {
		s.metrics.Fault("malformed_frame")
		return false
	}
	if !bytes.Equal(orig, resp) {
		s.metrics.Fault("malformed_frame")
	}
	if err := s.writeFrame(conn, resp); err != nil {
		log.Printf("mock-epp-server: write response: %v", err)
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
			log.Printf("epp <- domain:create (mismatch)")
			resp = s.domainMismatchCreDataResp(echoCltrid(xmlStr))
		case strings.Contains(xmlStr, "contact:create"):
			log.Printf("epp <- contact:create (mismatch)")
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
			log.Printf("epp <- %s", h.needle)
			return h.builder(xmlStr)
		}
	}
	log.Printf("epp <- unknown command")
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
			log.Printf("epp <- domain:create (mismatch)")
			resp = s.domainMismatchCreDataResp(echoCltrid(xmlStr))
		case "contact:create":
			log.Printf("epp <- contact:create (mismatch)")
			resp = s.contactMismatchCreDataResp(echoCltrid(xmlStr))
		default:
			resp = s.resp1000(echoCltrid(xmlStr))
		}
	} else if fr, ok := s.statelessFixture(res); ok {
		resp = fr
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
		log.Printf("epp <- hello")
		return greeting()
	case res.Name == "domain:check":
		log.Printf("epp <- domain:check")
		if strings.Contains(xmlStr, "</domain:name>") {
			return s.domainCheckResp(xmlStr) // v1.2.2-exact for domain:-prefixed requests
		}
		return s.domainCheckRespDecoded(res.Names)
	case strings.HasPrefix(res.Name, "domain:"):
		log.Printf("epp <- domain:")
		return s.resp1000(echoCltrid(xmlStr))
	case strings.HasPrefix(res.Name, "contact:"):
		log.Printf("epp <- contact:")
		return s.resp1000(echoCltrid(xmlStr))
	case strings.HasPrefix(res.Name, "host:"):
		log.Printf("epp <- host:")
		return s.resp1000(echoCltrid(xmlStr))
	}
	log.Printf("epp <- unknown command")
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
