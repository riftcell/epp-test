package eppsim

import (
	"log"
	"net"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/pkg/fault"
)

// fixtureRequest builds the fixture matching view of res. clID is "" in stateless mode.
func fixtureRequest(res command.Result, clID string) fixture.Request {
	req := fixture.Request{
		Command: res.Name, Login: clID, ExtNS: res.ExtNS, ClTRID: res.ClTRID,
		TransferOp: res.TransferOp, PollOp: res.PollOp, MsgID: res.MsgID,
	}
	if obj, _, found := strings.Cut(res.Name, ":"); found {
		req.Object = obj
	}
	switch {
	case strings.HasSuffix(res.Name, ":check"):
		req.IDs = res.Names
	case res.ObjID != "":
		req.IDs = []string{res.ObjID}
	}
	return req
}

// fixtureCounters returns the counter store and key for the session's state scope (D-03).
func (s *Server) fixtureCounters(sess *session) (*fixture.Counters, string) {
	switch s.cfg.StateScope {
	case ScopeConnection:
		if sess.fxCounts == nil {
			sess.fxCounts = fixture.NewCounters()
		}
		return sess.fxCounts, ""
	case ScopeRegistrar:
		return s.fxCounts, sess.clID
	case ScopeGlobal:
		return s.fxCounts, ""
	}
	return s.fxCounts, ""
}

// serveFixture is pipeline step 13b (D-12, D-19): fault -> fixture -> replay -> profile -> core. handled=false means no fixture
// applies (no match, exhausted sequence, or render error) and the caller continues to the core.
func (s *Server) serveFixture(conn net.Conn, engine *fault.FaultEngine, sess *session, res command.Result, xmlStr string) (handled, keep bool) {
	req := fixtureRequest(res, sess.clID)
	cs, key := s.fixtureCounters(sess)
	sel, ok := s.fixtures.Select(req, cs, key)
	if !ok {
		s.replayFallthrough(res)
		return false, true
	}
	var sv string
	svFn := func() string {
		if sv == "" {
			sv = s.nextSvTRID()
		}
		return sv
	}
	// Render BEFORE the effect: a render error falls through to the core, which then runs exactly once (research Q3).
	r, err := sel.Render(fixture.Env{ClTRID: res.ClTRID, SvTRID: svFn, Now: s.clock.Now(), Req: req})
	if err != nil {
		log.Printf("epp <- %s fixture=%s: %v (falling through to the core)", res.Name, sel.Name(), err)
		s.replayFallthrough(res)
		return false, true
	}
	s.countReplayHit(sel.Name())
	if sel.Effect() {
		s.runFixtureEffect(sess, res, xmlStr, sel.Name())
	}
	resp := r.Raw // raw xml:/file: bodies are written verbatim (D-07)
	if resp == nil {
		// Render escapes msg for XML text and result.Build escapes Spec.Msg again, so decode once here.
		resp = s.buildSessionResult(sess, result.Spec{
			Code: r.Code, Msg: decodeRawText(r.Msg), ResData: r.ResData, Ext: r.Ext,
			ClTRID: res.ClTRID, SvTRID: svFn(),
		})
	}
	if r.Delay > 0 {
		time.Sleep(r.Delay)
	}
	log.Printf("epp <- %s fixture=%s step=%d", res.Name, sel.Name(), sel.Step()+1)
	return true, s.writeOpResponse(conn, engine, resp)
}

// runFixtureEffect runs the real core command for effect: core (D-09) and discards its response. The core decides
// every state change through the invariant-checked store paths; a rejection leaves state untouched (D-10).
func (s *Server) runFixtureEffect(sess *session, res command.Result, xmlStr, name string) {
	var spec result.Spec
	ok := true
	if res.Name == "poll" {
		spec = s.pollSpec(sess, res) // ack dequeues, req does not: exactly the core's behaviour
	} else {
		spec, ok = s.objectSpec(sess, res, []byte(xmlStr))
	}
	switch {
	case !ok:
		log.Printf("epp <- fixture %s: effect skipped (no core handler for %s)", name, res.Name)
	case spec.Code >= result.CodeUnknownCommand:
		log.Printf("epp <- fixture %s: effect skipped (%d)", name, spec.Code)
	default:
		log.Printf("epp <- fixture %s: effect applied (%d)", name, spec.Code)
	}
}

// statelessFixture answers a classified stateless command from the fixture set (D-13: matching and responses only;
// effect: core is rejected at startup). Counters are global; there is no session, so match.login never matches.
func (s *Server) statelessFixture(res command.Result) ([]byte, bool) {
	if s.fixtures == nil || res.Name == "" || res.Name == "hello" || res.Name == "login" || res.Name == "logout" {
		return nil, false
	}
	req := fixtureRequest(res, "")
	sel, ok := s.fixtures.Select(req, s.fxCounts, "")
	if !ok {
		return nil, false
	}
	var sv string
	svFn := func() string {
		if sv == "" {
			sv = s.nextSvTRID()
		}
		return sv
	}
	r, err := sel.Render(fixture.Env{ClTRID: res.ClTRID, SvTRID: svFn, Now: s.clock.Now(), Req: req})
	if err != nil {
		log.Printf("epp <- %s fixture=%s: %v (falling through)", res.Name, sel.Name(), err)
		return nil, false
	}
	resp := r.Raw
	if resp == nil {
		// Render escapes msg and result.Build escapes it again, so decode once here (as serveFixture does).
		resp = s.buildResult(result.Spec{Code: r.Code, Msg: decodeRawText(r.Msg), ResData: r.ResData, Ext: r.Ext, ClTRID: res.ClTRID, SvTRID: svFn()})
	}
	if r.Delay > 0 {
		time.Sleep(r.Delay)
	}
	s.countReplayHit(sel.Name())
	log.Printf("epp <- %s fixture=%s step=%d", res.Name, sel.Name(), sel.Step()+1)
	return resp, true
}

// countReplayHit counts a replay fixture answer; user fixtures are not counted.
func (s *Server) countReplayHit(name string) {
	if strings.HasPrefix(name, "replay:") {
		s.metrics.Replay(true)
	}
}

// replayFallthrough counts a replay miss when no fixture answered a real command and the
// miss is not strict (strict misses are counted where the 2400 is built).
func (s *Server) replayFallthrough(res command.Result) {
	if s.cfg.Replay != nil && !s.replayStrict && command.IsCommandName(res.Name) {
		s.metrics.Replay(false)
	}
}

// replayMissID returns the primary id of res truncated to 64 runes, or "".
func replayMissID(res command.Result) string {
	ids := fixtureRequest(res, "").IDs
	if len(ids) == 0 {
		return ""
	}
	if r := []rune(ids[0]); len(r) > 64 {
		return string(r[:64]) + "..."
	}
	return ids[0]
}

// replayMissMsg is the 2400 message of a strict-replay miss (D-07): the command and, when present, its id.
func replayMissMsg(res command.Result) string {
	msg := "replay: no recorded response for " + res.Name
	if id := replayMissID(res); id != "" {
		msg += " " + id
	}
	return msg
}

// logReplayMiss logs a strict-replay miss and returns the 2400 message.
func (s *Server) logReplayMiss(res command.Result) string {
	log.Printf("epp <- %s replay-strict: no recorded response (id=%s)", res.Name, replayMissID(res))
	return replayMissMsg(res)
}
