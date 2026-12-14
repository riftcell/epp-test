package eppsim

import (
	"slices"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

const (
	offeredVersion = "1.0"
	offeredLang    = "en"
)

// offeredObjURIs must match the services advertised by greeting().
var offeredObjURIs = []string{command.NSDomain, command.NSContact, command.NSHost}

// offeredExtURIs returns the extension URIs the stateful greeting advertises (D-20). secDNS-1.1 is always
// offered; rgp-1.0 is added when Config.RGP is on.
func (s *Server) offeredExtURIs() []string {
	out := []string{command.NSSecDNS}
	if s.cfg.RGP {
		out = append(out, command.NSRGP)
	}
	if s.prof != nil {
		for _, u := range s.prof.ExtURIs() {
			if !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	return out
}

func (s *Server) isOfferedExt(uri string) bool { return slices.Contains(s.offeredExtURIs(), uri) }

// statefulGreeting is the stateful-mode greeting: the base greeting plus svcExtension.
func (s *Server) statefulGreeting() []byte {
	label := ""
	if s.prof != nil {
		label = s.prof.Label()
	}
	return statefulGreetingAt(s.clock.Now(), s.offeredExtURIs(), label)
}

type sessionState int

const (
	statePreLogin sessionState = iota
	stateLoggedIn
)

// session is the per-connection state. It is owned by the handleConn goroutine, so it needs no locking.
type session struct {
	state   sessionState
	clID    string // sponsoring registrar for later phases (CORE-03)
	objURIs map[string]struct{}
	extURIs map[string]struct{}
	gen     uint64          // Server.gen at login; a mismatch means a Reset happened since
	reg     *store.Registry // registry for object commands, resolved at login (D-11)

	fxCounts *fixture.Counters // connection-scope fixture counters; allocated lazily
}

func newSession() *session {
	return &session{state: statePreLogin}
}

func (s *session) loggedIn() bool { return s.state == stateLoggedIn }

// login records the credentials' clID and the declared services.
func (s *session) login(l *command.Login) {
	s.state = stateLoggedIn
	s.clID = l.ClID
	s.objURIs = make(map[string]struct{}, len(l.ObjURIs))
	for _, u := range l.ObjURIs {
		s.objURIs[u] = struct{}{}
	}
	s.extURIs = make(map[string]struct{}, len(l.ExtURIs))
	for _, u := range l.ExtURIs {
		s.extURIs[u] = struct{}{}
	}
}

func (s *session) hasObjURI(uri string) bool {
	_, ok := s.objURIs[uri]
	return ok
}

func (s *session) hasExtURI(uri string) bool {
	_, ok := s.extURIs[uri]
	return ok
}

func isOffered(objURI string) bool {
	for _, u := range offeredObjURIs {
		if u == objURI {
			return true
		}
	}
	return false
}
