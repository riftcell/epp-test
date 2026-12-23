package eppsim

// Metrics wiring helpers (Phase 23, OBS-01..03).
//
// Per-connection command label carrier: handleConn wraps the connection in an *obsConn, a thin
// net.Conn wrapper that embeds the connection plus the command label of the frame being served.
// The label is owned by the handleConn goroutine (set once per received frame, after
// command.Parse and before dispatch; read in writeFrame), so no locking and no package-level
// map are needed. writeFrame unwraps *obsConn to reach *tapConn. The greeting is written with an
// empty label and is therefore never counted as a command.
//
// Labels are sanitised: only vocabulary command names (plus hello/login/logout) are used and
// everything else is "other". No client-supplied text ever becomes a label value (D-03).

import (
	"bytes"
	"net"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppxsd"
	"github.com/riftcell/epp-test/pkg/fault"
)

// obsConn carries the per-connection command label.
type obsConn struct {
	net.Conn
	label string
	start time.Time        // when the frame being served was fully read (latency start)
	split *fault.SplitSpec // split_writes spec for outgoing frames; nil when off

	// Response self-check state, owned by the handleConn goroutine like label.
	src            respSrc        // origin of the response being written
	reqSchemaValid bool           // schema validity of the request being served
	reqRes         *eppxsd.Result // memoised request validation for the frame being served; nil when not run
}

// setLabel records the label for the frame about to be served; no-op on a bare conn.
func setLabel(conn net.Conn, name string, start time.Time) {
	if oc, ok := conn.(*obsConn); ok {
		oc.label = commandLabel(name)
		oc.start = start
	}
}

// commandLabel maps a parsed command name to an allowlisted label.
func commandLabel(name string) string {
	switch name {
	case "hello", "login", "logout":
		return name
	}
	if command.IsCommandName(name) {
		return name
	}
	return "other"
}

// resultCode extracts the first <result code="NNNN" from a response body, or "unparsed".
func resultCode(b []byte) string {
	const marker = `<result code="`
	i := bytes.Index(b, []byte(marker))
	if i < 0 {
		return "unparsed"
	}
	rest := b[i+len(marker):]
	if len(rest) < 5 || rest[4] != '"' {
		return "unparsed"
	}
	for _, c := range rest[:4] {
		if c < '0' || c > '9' {
			return "unparsed"
		}
	}
	if rest[0] != '1' && rest[0] != '2' {
		return "unparsed"
	}
	return string(rest[:4])
}
