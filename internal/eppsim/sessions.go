package eppsim

import (
	"net"
	"sync/atomic"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// SessionStats are cumulative counters for one registrar plus its live session count.
type SessionStats struct {
	Logins      uint64 `json:"logins"`
	Logouts     uint64 `json:"logouts"`
	Disconnects uint64 `json:"disconnects"`
	Active      int    `json:"active"`
}

// SessionInfo is the Sessions() result. Active counts logged-in sessions across all registrars.
type SessionInfo struct {
	Registrars map[string]SessionStats `json:"registrars"`
	Active     int                     `json:"active"`
}

// connRec tracks one accepted connection. Fields other than stale are guarded by Server.mu.
type connRec struct {
	conn      net.Conn
	clID      string          // "" until login succeeds
	reg       *store.Registry // set at login; used to enumerate ScopeConnection registries
	loggedOut bool            // logout accepted
	ended     bool            // counters already finalised
	stale     atomic.Bool     // set when a per-registrar reset closed this conn
}

// sessionCounters are the cumulative per-registrar counters; guarded by Server.mu.
type sessionCounters struct {
	logins, logouts, disconnects uint64
}

// counter returns the counters for clID, creating them; caller holds s.mu.
func (s *Server) counter(clID string) *sessionCounters {
	c := s.sessCounts[clID]
	if c == nil {
		c = &sessionCounters{}
		s.sessCounts[clID] = c
	}
	return c
}

// recFor returns the record tracked for the raw connection, or nil.
func (s *Server) recFor(conn net.Conn) *connRec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[conn]
}

// sessionLogin records a successful login on rec.
func (s *Server) sessionLogin(rec *connRec, clID string, reg *store.Registry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec.clID = clID
	rec.reg = reg
	s.counter(clID).logins++
}

// sessionLogout records an accepted logout on rec.
func (s *Server) sessionLogout(rec *connRec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec.loggedOut = true
	if rec.clID != "" {
		s.counter(rec.clID).logouts++
	}
}

// finishRecLocked finalises counters for rec once; caller holds s.mu.
func (s *Server) finishRecLocked(rec *connRec) {
	if rec.ended {
		return
	}
	rec.ended = true
	if rec.clID != "" && !rec.loggedOut {
		s.counter(rec.clID).disconnects++
	}
}

// closeConnsForLocked closes and finalises every live connection logged in as clID; caller holds s.mu.
func (s *Server) closeConnsForLocked(clID string) {
	for _, rec := range s.conns {
		if rec.clID != clID || rec.ended {
			continue
		}
		rec.stale.Store(true)
		s.finishRecLocked(rec)
		_ = rec.conn.Close() //nolint:errcheck // best-effort close, see CONVENTIONS.md §3
	}
}

// Sessions reports per-registrar cumulative login, logout and disconnect counts and live session counts.
// Counters are never zeroed; Reset updates them synchronously.
func (s *Server) Sessions() SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := SessionInfo{Registrars: make(map[string]SessionStats, len(s.sessCounts))}
	for id, c := range s.sessCounts {
		info.Registrars[id] = SessionStats{Logins: c.logins, Logouts: c.logouts, Disconnects: c.disconnects}
	}
	for _, rec := range s.conns {
		if rec.clID == "" || rec.ended {
			continue
		}
		st := info.Registrars[rec.clID]
		st.Active++
		info.Registrars[rec.clID] = st
		info.Active++
	}
	return info
}

// liveConns counts tracked connections that have not ended; caller holds s.mu.
func (s *Server) liveConnsLocked() int {
	n := 0
	for _, rec := range s.conns {
		if !rec.ended {
			n++
		}
	}
	return n
}
