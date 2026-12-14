package eppsim

import "net"

// tapConn wraps a connection when the self-tap is on (D-18). writeFrame records the last response frame written
// while a request is pending; handleConn hands the pair to the recorder after dispatch.
type tapConn struct {
	net.Conn
	s       *Server
	greeted bool   // the first frame (greeting) went to ObserveGreeting
	req     []byte // pending request (copy), nil when none
	resp    []byte // last frame written for req (copy)
}

// begin marks a request as pending.
func (t *tapConn) begin(req []byte) {
	t.req = append([]byte(nil), req...)
	t.resp = nil
}

// capture stores a copy of a written frame: the greeting before the first request, else the pending response.
func (t *tapConn) capture(b []byte) {
	if t.req == nil {
		if !t.greeted {
			t.greeted = true
			t.s.cfg.Record.ObserveGreeting(b)
		}
		return
	}
	t.resp = append([]byte(nil), b...)
}

// tapRecord hands a completed exchange to the recorder and clears the pending state. A command that got no
// response (hang, disconnect fault) stores nothing. Record errors are warned once inside the Writer.
func (s *Server) tapRecord(t *tapConn) {
	if t.req != nil && t.resp != nil {
		_ = s.cfg.Record.Record(t.req, t.resp) //nolint:errcheck // Writer warns once and never fails the session
	}
	t.req, t.resp = nil, nil
}
