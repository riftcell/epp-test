package eppsim

// Response self-check (XSD-03). Generation sites call checkResponse with the bytes they are about to
// write; the check never changes them. It is deliberately not part of writeFrame, which cannot tell a
// generated response from replay output, a fixture file or a fault-injected frame.

import (
	"fmt"
	"net"
	"sync"

	"github.com/riftcell/epp-test/internal/eppxsd"
)

// respSrc is where a response came from.
type respSrc int

const (
	srcGenerated respSrc = iota // built by the simulator
	srcReplay                   // compiled from a recording
	srcFixture                  // user fixture, including raw xml:/file: bodies
)

// bundleLoads counts validator builds (tests assert a disabled check never loads the bundle).
var bundleLoads int64 //nolint:unused // counted here, read by the unit-tagged tests

var bundleLoadsMu sync.Mutex

type xsdState struct {
	once sync.Once
	val  eppxsd.Validator
}

// enabled reports whether any response check is configured.
func (s *Server) xsdEnabled() bool {
	return s.cfg.ValidateResponses || s.cfg.ResponseCheckHook != nil
}

// requestsChecked reports whether request validation is configured and applicable (never in replay mode).
func (s *Server) requestsChecked() bool {
	m := s.cfg.ValidateRequests
	return (m == ValidateWarn || m == ValidateReject) && s.cfg.Replay == nil
}

// requestResult validates a request frame once per read-loop iteration and memoises it on the connection.
// It returns nil when no validator is available.
func (s *Server) requestResult(conn net.Conn, xmlStr string) *eppxsd.Result {
	oc := connCheck(conn)
	if oc != nil && oc.reqRes != nil {
		return oc.reqRes
	}
	v := s.validator()
	if v == nil {
		return nil
	}
	r := v.Validate([]byte(xmlStr), eppxsd.DirRequest)
	if oc != nil {
		oc.reqRes = &r
	}
	return &r
}

// validator builds the schema validator on first use. A load failure is logged once and disables the check.
func (s *Server) validator() eppxsd.Validator {
	s.xsd.once.Do(func() {
		if s.cfg.XSDValidator != nil {
			s.xsd.val = s.cfg.XSDValidator
			return
		}
		bundleLoadsMu.Lock()
		bundleLoads++
		bundleLoadsMu.Unlock()
		v, err := eppxsd.Bundle()
		if err != nil {
			s.logf("mock-epp-server: xsd: schema bundle unavailable, response check disabled: %v", err)
			return
		}
		s.xsd.val = v
	})
	return s.xsd.val
}

// checkResponse validates one response about to be written. reqValid=false (the request itself was
// schema-invalid, so the response may echo client data) skips the check.
func (s *Server) checkResponse(b []byte, src respSrc, reqValid bool) {
	if !s.xsdEnabled() || !reqValid {
		return
	}
	if src != srcGenerated && !s.cfg.ValidateReplayed {
		return
	}
	v := s.validator()
	if v == nil {
		return
	}
	res := v.Validate(b, eppxsd.DirResponse)
	if res.OK() {
		return
	}
	first := res.Issues[0]
	s.logf("xsd: invalid response (%s: %s)", first.Element, first.Reason)
	s.metrics.Schema("response", "logged")
	if s.cfg.ResponseCheckHook != nil {
		issues := make([]string, len(res.Issues))
		for i, is := range res.Issues {
			issues[i] = fmt.Sprintf("%s: %s", is.Path, is.Reason)
		}
		s.cfg.ResponseCheckHook(b, issues)
	}
}

// connCheck returns the per-connection check state, or nil on a bare conn.
func connCheck(conn net.Conn) *obsConn {
	oc, ok := conn.(*obsConn)
	if !ok {
		return nil
	}
	return oc
}

// checkConn checks b using the source and request validity recorded on the connection.
func (s *Server) checkConn(conn net.Conn, b []byte) {
	if !s.xsdEnabled() {
		return
	}
	src, reqValid := srcGenerated, true
	if oc := connCheck(conn); oc != nil {
		src, reqValid = oc.src, oc.reqSchemaValid
	}
	s.checkResponse(b, src, reqValid)
}

// markSrc records the origin of the response the connection is about to write.
func markSrc(conn net.Conn, src respSrc) {
	if oc := connCheck(conn); oc != nil {
		oc.src = src
	}
}
