package eppsim

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/pkg/fault"
)

// nextSvTRID allocates the next server transaction id.
func (s *Server) nextSvTRID() string { return "mock-" + strconv.FormatInt(s.svTRID.Add(1), 10) }

// buildResult renders a table-driven response; a fresh svTRID is allocated unless the caller pre-set one
// (fixtures share one id between {{svTRID}} and the envelope).
func (s *Server) buildResult(spec result.Spec) []byte {
	if spec.SvTRID == "" {
		spec.SvTRID = s.nextSvTRID()
	}
	return result.Build(spec)
}

// buildSessionResult is buildResult plus the opt-in msgQ piggyback (D-24): post-login responses carry
// <msgQ count id/> while the session queue is non-empty. The snapshot is taken after the command ran.
// Never used for the greeting, login or logout; responses that already set MsgQ (poll) are left alone.
func (s *Server) buildSessionResult(sess *session, spec result.Spec) []byte {
	if s.cfg.PollPiggyback && sess != nil && sess.loggedIn() && sess.reg != nil && spec.MsgQ == "" {
		if n, id := sess.reg.QueueHead(sess.clID); n > 0 {
			spec.MsgQ = msgQCount(n, id)
		}
	}
	return s.buildResult(spec)
}

// writeDirect writes a frame without the response-fault engine.
func (s *Server) writeDirect(conn net.Conn, b []byte) bool {
	s.checkConn(conn, b)
	if err := s.writeFrame(conn, b); err != nil {
		s.logf("mock-epp-server: write response: %v", err)
		return false
	}
	return true
}

// decodeRawText decodes XML entities in raw element text, because result.Build escapes decoded
// text. It returns raw unchanged when the text cannot be decoded as plain character data.
func decodeRawText(raw string) string {
	dec := xml.NewDecoder(strings.NewReader("<v>" + raw + "</v>"))
	dec.Strict = true
	var sb strings.Builder
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return raw
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 1 {
				return raw
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			sb.Write(t)
		}
	}
	return sb.String()
}

// statefulGuard answers a guard-rejected frame with a syntax error; the connection stays open.
func (s *Server) statefulGuard(conn net.Conn, sess *session, res command.Result, xmlStr string) bool {
	s.logf("epp <- rejected frame (%s)", res.Guard)
	return s.writeDirect(conn, s.buildSessionResult(sess, result.Spec{
		Code:   result.CodeSyntaxError,
		ClTRID: decodeRawText(echoCltrid(xmlStr)),
		Value:  res.Guard.String(),
		Reason: "rejected by input guard (DOCTYPE, processing instruction or nesting depth)",
	}))
}

// serveStateful dispatches one frame through the session state machine. It returns false when
// the connection must close.
func (s *Server) serveStateful(conn net.Conn, engine *fault.FaultEngine, sess *session, res command.Result, xmlStr string) bool {
	// Coordinate with Reset: commands run under the read lock; a session from before a Reset is dropped so
	// a frame read before the reset never mutates the fresh state.
	//
	// The fault engine runs, and any delay sleeps, BEFORE the read lock so a delayed command never blocks
	// Reset or other connections. A session that was current before a Reset is still dropped afterwards by
	// the generation check below.
	needsEngine := !res.Malformed && res.Name != "login" && res.Name != "logout"
	var opAction fault.FaultAction
	if needsEngine {
		faultName := res.Name
		if res.Name == "hello" {
			faultName = "" // hello counts toward disconnect_after but never matches by name
		}
		a, ok := s.preOp(engine, faultName, xmlStr)
		if !ok {
			return false
		}
		opAction = a
	}
	if res.Name == "login" && !res.Malformed {
		clID := ""
		if res.Login != nil {
			clID = res.Login.ClID
		}
		engine.SetLogin(clID)
		s.refreshSplit(conn, engine)
		if d := engine.LoginDelay(); d > 0 {
			s.metrics.Fault("login_delay")
			time.Sleep(d)
		}
	}
	s.cmdMu.RLock()
	defer s.cmdMu.RUnlock()
	if sess.loggedIn() && sess.gen != s.gen.Load() {
		return false
	}
	if sess.rec != nil && sess.rec.stale.Load() {
		return false
	}
	// 1. Malformed XML: syntax error, no fault engine (D-03).
	if res.Malformed {
		return s.writeDirect(conn, s.buildSessionResult(sess, result.Spec{
			Code:   result.CodeSyntaxError,
			ClTRID: decodeRawText(echoCltrid(xmlStr)),
			Reason: "request is not well-formed EPP XML",
		}))
	}
	// 2. hello is allowed in every state.
	if res.Name == "hello" {
		s.logf("epp <- hello")
		return s.writeOpResponse(conn, engine, s.statefulGreeting())
	}
	// 3. login.
	if res.Name == "login" {
		return s.statefulLogin(conn, engine, sess, res)
	}
	// 4. logout.
	if res.Name == "logout" {
		if !sess.loggedIn() {
			return s.writeDirect(conn, s.buildResult(result.Spec{
				Code: result.CodeUseError, ClTRID: res.ClTRID, Value: "logout", Reason: "not logged in",
			}))
		}
		s.logf("epp <- logout clID=%s", sess.clID)
		if sess.rec != nil {
			s.sessionLogout(sess.rec)
		}
		s.writeDirect(conn, s.buildResult(result.Spec{Code: result.CodeEndingSession, ClTRID: res.ClTRID}))
		return false
	}
	// 5. Fault engine: delay and disconnect apply to rejected commands too.
	reject := func(code result.Code, value, reason string) bool {
		return s.writeOpResponse(conn, engine, s.buildSessionResult(sess, result.Spec{
			Code: code, ClTRID: res.ClTRID, Value: value, Reason: reason,
		}))
	}
	// 6. No command element.
	if res.Op == "" {
		if s.prof != nil {
			if cmd, ok := s.prof.ProfileCommand(s.profileEnv(sess), []byte(xmlStr)); ok {
				return s.serveProfileCommand(conn, engine, sess, cmd)
			}
		}
		return reject(result.CodeSyntaxError, "", "no command element")
	}
	// 7. Unknown command, in every state.
	if res.Name == "" && !command.IsObjectOp(res.Op) {
		return reject(result.CodeUnknownCommand, res.Op, "unknown command")
	}
	// 8. Login required.
	if !sess.loggedIn() {
		label := res.Name
		if label == "" {
			label = res.Op
		}
		return reject(result.CodeUseError, label, "login required")
	}
	// 9. Known op in an unknown or unbound object namespace.
	if res.Name == "" && command.IsObjectOp(res.Op) {
		if res.ObjNS == "" {
			return reject(result.CodeSyntaxError, res.Op, "missing object element")
		}
		return reject(result.CodeUnimplementedObjectService, res.ObjNS, "object namespace not offered by this server")
	}
	// 10. Services declared at login (D-16, D-17): enforced only with strict services.
	if command.IsObjectOp(res.Op) && res.Name != "" && !sess.hasObjURI(res.ObjNS) {
		if s.cfg.StrictServices {
			return reject(result.CodeUnimplementedObjectService, res.ObjNS, "object namespace not declared at login")
		}
		s.logf("epp <- %s uses undeclared objURI %q (not enforced)", res.Name, res.ObjNS)
	}
	for _, ns := range res.ExtNS {
		if ns == command.NSSecDNS10 {
			return reject(result.CodeUnimplementedExtension, ns, "secDNS-1.0 (RFC 4310) is not supported; use "+command.NSSecDNS)
		}
		if sess.hasExtURI(ns) {
			continue
		}
		if s.cfg.StrictServices {
			return reject(result.CodeUnimplementedExtension, ns, "extension not declared at login")
		}
		s.logf("epp <- %s uses undeclared extURI %q (not enforced)", res.Name, ns)
	}
	// 12. check limits.
	if strings.HasSuffix(res.Name, ":check") {
		if res.Targets == 0 {
			obj, _, _ := strings.Cut(res.Name, ":")
			return reject(result.CodeParamMissing, command.TargetLocal(obj), "check needs at least one target")
		}
		if s.namesExceeded(res.Targets) {
			return reject(result.CodePolicyError, strconv.Itoa(res.Targets),
				fmt.Sprintf("at most %d names per check", s.cfg.Limits.MaxCheckNames))
		}
	}
	// 13. Mismatch fault. Poll never honoured mismatch (it was dispatched before this step until Phase 14), and still does not.
	if opAction == fault.ActionMismatch && res.Name != "poll" {
		s.metrics.Fault("mismatch")
		s.logf("epp <- %s (mismatch)", res.Name)
		now := s.clock.Now()
		switch res.Name {
		case "domain:create":
			return s.writeOpResponse(conn, engine, s.domainMismatchCreDataRespAt(echoCltrid(xmlStr), now, now.AddDate(1, 0, 0)))
		case "contact:create":
			return s.writeOpResponse(conn, engine, s.contactMismatchCreDataRespAt(echoCltrid(xmlStr), now))
		default:
			return s.writeOpResponse(conn, engine, s.buildSessionResult(sess, result.Spec{Code: result.CodeSuccess, ClTRID: res.ClTRID}))
		}
	}
	// 13b. Fixture layer (Phase 14 D-12, D-19): fault -> fixture -> replay -> profile -> core. Guards, check limits and the
	// mismatch fault have already answered; hello, login and logout returned at steps 2-4.
	if s.fixtures != nil {
		if handled, keep := s.serveFixture(conn, engine, sess, res, xmlStr); handled {
			return keep
		}
		if s.replayStrict && command.IsCommandName(res.Name) {
			s.metrics.Replay(false)
			return s.writeOpResponse(conn, engine, s.buildSessionResult(sess, result.Spec{
				Code: result.CodeCommandFailed, Msg: s.logReplayMiss(res), ClTRID: res.ClTRID,
			}))
		}
	}
	// 14a. poll.
	if res.Name == "poll" {
		return s.statefulPoll(conn, engine, sess, res)
	}
	// 14b. Body: store-backed object commands; others fall through to the stateless-style success (D-01).
	s.logf("epp <- %s", res.Name)
	spec, handled := s.objectSpec(sess, res, []byte(xmlStr))
	if !handled {
		spec = result.Spec{Code: result.CodeSuccess}
	}
	spec.ClTRID = res.ClTRID
	return s.writeOpResponse(conn, engine, s.buildSessionResult(sess, spec))
}

// statefulLogin evaluates a login. Failures leave the session pre-login and the connection open.
func (s *Server) statefulLogin(conn net.Conn, engine *fault.FaultEngine, sess *session, res command.Result) bool {
	fail := func(code result.Code, value, reason string) bool {
		return s.writeDirect(conn, s.buildResult(result.Spec{
			Code: code, ClTRID: res.ClTRID, Value: value, Reason: reason,
		}))
	}
	if sess.loggedIn() {
		return fail(result.CodeUseError, "login", "already logged in; send logout first")
	}
	faultFail := fail
	fail = func(code result.Code, value, reason string) bool {
		s.metrics.Login(false)
		return faultFail(code, value, reason)
	}
	action, _ := engine.OnLoginAttempt(conn) //nolint:errcheck // OnLoginAttempt never returns a non-nil error; conn parameter is unused in current impl
	switch action {
	case fault.ActionHang:
		s.metrics.Fault("login_hang")
		return true
	case fault.ActionDisconnect:
		s.metrics.Fault("login_disconnect")
		return false
	case fault.ActionDeny:
		s.metrics.Fault("login_deny")
		return faultFail(result.CodeAuthenticationError, "login", "login refused by fault profile (login-mode)")
	default: // ActionAllow: evaluate for real (D-07)
	}
	l := res.Login
	if l == nil || l.ClID == "" {
		return fail(result.CodeParamMissing, "clID", "clID is required")
	}
	if l.PW == "" {
		return fail(result.CodeParamMissing, "pw", "pw is required")
	}
	if l.Version != "" && l.Version != offeredVersion {
		return fail(result.CodeUnimplementedVersion, l.Version, "server offers version "+offeredVersion)
	}
	if l.Lang != "" && l.Lang != offeredLang {
		return fail(result.CodeUnimplementedOption, l.Lang, "server offers lang "+offeredLang)
	}
	for _, u := range l.ObjURIs {
		if isOffered(u) {
			continue
		}
		if s.cfg.StrictServices {
			return fail(result.CodeUnimplementedObjectService, u, "objURI not offered in greeting")
		}
		s.logf("epp <- login clID=%s declares objURI %q not offered (not enforced)", l.ClID, u)
	}
	for _, u := range l.ExtURIs { // the greeting offers the extensions in offeredExtURIs
		if s.isOfferedExt(u) {
			continue
		}
		if s.cfg.StrictServices {
			return fail(result.CodeUnimplementedObjectService, u, "extURI not offered in greeting")
		}
		s.logf("epp <- login clID=%s declares extURI %q not offered (not enforced)", l.ClID, u)
	}
	if !s.auth.check(l.ClID, l.PW) {
		s.logf("epp <- login clID=%s rejected", l.ClID)
		return fail(result.CodeAuthenticationError, "login", "invalid clID or password")
	}
	if l.NewPW != "" {
		s.auth.change(l.ClID, l.NewPW)
	}
	sess.canon = nil
	if s.prof != nil && len(s.prof.ExtAliases()) > 0 {
		sess.canon = s.canonExt
	}
	sess.login(l)
	sess.reg = s.registryFor(l.ClID)
	sess.gen = s.gen.Load()
	if sess.rec != nil {
		s.sessionLogin(sess.rec, l.ClID, sess.reg)
	}
	s.logf("epp <- login clID=%s", l.ClID)
	s.metrics.Login(true)
	return s.writeDirect(conn, s.buildResult(result.Spec{Code: result.CodeSuccess, ClTRID: res.ClTRID}))
}

// pollSpec serves the session's FIFO queue (D-17, D-18) and returns the response Spec without writing it.
// An ack dequeues; a req does not.
func (s *Server) pollSpec(sess *session, res command.Result) result.Spec {
	spec := result.Spec{}
	switch {
	case res.PollOp == "req":
		spec.Code = result.CodeNoMessages
		if sess.reg != nil {
			if m, n, ok := sess.reg.PollReq(sess.clID); ok {
				spec.Code, spec.MsgQ, spec.ResData = result.CodeAckToDequeue, msgQFull(m, n), messageResData(m)
				spec.Ext = m.Ext
			}
		}
	case res.PollOp == "ack" && res.MsgID == "":
		spec.Code, spec.Value, spec.Reason = result.CodeParamMissing, "msgID", "poll ack requires msgID"
	case res.PollOp == "ack":
		if sess.reg == nil {
			spec.Code, spec.Value, spec.Reason = result.CodeObjectDoesNotExist, res.MsgID, "no message with this msgID (queue is empty)"
			break
		}
		n, err := sess.reg.PollAck(sess.clID, res.MsgID)
		if err != nil {
			spec = storeErrSpec(err)
		} else {
			spec.Code, spec.MsgQ = result.CodeSuccess, msgQCount(n, res.MsgID) // count="0" when emptied
		}
	default:
		spec.Code, spec.Value, spec.Reason = result.CodeSyntaxError, res.PollOp, `poll op must be "req" or "ack"`
	}
	spec.ClTRID = res.ClTRID
	return spec
}

// statefulPoll writes the poll response.
func (s *Server) statefulPoll(conn net.Conn, engine *fault.FaultEngine, sess *session, res command.Result) bool {
	spec := s.pollSpec(sess, res)
	s.logf("epp <- poll %s", res.PollOp)
	return s.writeOpResponse(conn, engine, s.buildSessionResult(sess, spec))
}

// serveProfileCommand answers a profile-specific command that has no command element (nic.at withdraw). It needs a
// logged-in session, and under strict services the extension namespace declared at login.
func (s *Server) serveProfileCommand(conn net.Conn, engine *fault.FaultEngine, sess *session, cmd profile.ProfileCmd) bool {
	answer := func(spec result.Spec) bool {
		spec.ClTRID = cmd.ClTRID
		return s.writeOpResponse(conn, engine, s.buildSessionResult(sess, spec))
	}
	if !sess.loggedIn() {
		return answer(result.Spec{Code: result.CodeUseError, Value: cmd.Name, Reason: "login required"})
	}
	if cmd.NS != "" && !sess.hasExtURI(cmd.NS) {
		if s.cfg.StrictServices {
			return answer(result.Spec{Code: result.CodeUnimplementedExtension, Value: cmd.NS, Reason: "extension not declared at login"})
		}
		s.logf("epp <- %s uses undeclared extURI %q (not enforced)", cmd.Name, cmd.NS)
	}
	if cmd.Reject != nil {
		return answer(*cmd.Reject)
	}
	s.logf("epp <- %s", cmd.Name)
	if err := cmd.Run(sess.reg, sess.clID); err != nil {
		return answer(storeErrSpec(err))
	}
	return answer(result.Spec{Code: result.CodeSuccess})
}
