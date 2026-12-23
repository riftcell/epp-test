package eppsim

// Request schema validation (XSD-04, XSD-05). validateRequest runs after the structural guards and before
// the fault engine and dispatch, so a rejected request never reaches state or fault counters.

import (
	"fmt"
	"net"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppxsd"
)

// validateRequest validates one request frame. handled=true means a reply was written (or the write failed,
// closeConn=true) and the caller must not dispatch the frame.
func (s *Server) validateRequest(conn net.Conn, sess *session, res command.Result, xmlStr string) (handled, closeConn bool) {
	if !s.requestsChecked() {
		return false, false
	}
	r := s.requestResult(conn, xmlStr)
	if r == nil {
		return false, false
	}
	// Namespaces with no loaded schema are skipped by the validator, which warns once per namespace per process.
	if r.OK() {
		return false, false
	}
	issue := r.Issues[0]
	if res.Malformed && issue.Element == "" && issue.Reason == "" {
		issue = eppxsd.Issue{Reason: "not well-formed XML"}
	}
	outcome := "warn"
	if s.cfg.ValidateRequests == ValidateReject {
		outcome = "reject"
	}
	s.metrics.Schema("request", outcome)
	s.logf("xsd: request failed schema (%s: %s)", issue.Element, issue.Reason)
	if outcome == "warn" {
		return false, false
	}

	spec := result.Spec{Code: result.CodeSyntaxError, ClTRID: decodeRawText(echoCltrid(xmlStr))}
	if sess != nil && sess.loggedIn() && issue.Element != "" {
		spec.Value = issue.Element
		if issue.Line > 0 {
			spec.Reason = fmt.Sprintf("%s line %d: %s", issue.Element, issue.Line, issue.Reason)
		} else {
			spec.Reason = fmt.Sprintf("%s: %s", issue.Element, issue.Reason)
		}
	}
	var b []byte
	if s.cfg.Mode == ModeStateful {
		b = s.buildSessionResult(sess, spec)
		return true, !s.writeDirect(conn, b)
	}
	b = s.buildResult(spec)
	s.checkConn(conn, b)
	if err := s.writeFrame(conn, b); err != nil {
		s.logf("mock-epp-server: write response: %v", err)
		return true, true
	}
	return true, false
}
