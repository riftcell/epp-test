package fixture

import (
	"path"
	"slices"
)

// Request is the matching and templating view of one classified command, built by the server from command.Result.
type Request struct {
	Command    string   // command.Result.Name, e.g. "domain:create", "poll"
	Object     string   // "domain" | "contact" | "host" | "" (poll)
	IDs        []string // check: Result.Names; other object commands: [Result.ObjID] when non-empty; else nil
	Login      string   // session clID; "" in stateless mode
	ExtNS      []string // Result.ExtNS
	ClTRID     string   // decoded client transaction id
	TransferOp string
	PollOp     string
	MsgID      string
}

// Field returns a request field for {{req "name"}}; names are RequestFields(). For a multi-target check, id is the first target.
func (r Request) Field(name string) (string, bool) {
	switch name {
	case "id", "name":
		if len(r.IDs) > 0 {
			return r.IDs[0], true
		}
		return "", true
	case "clID":
		return r.Login, true
	case "clTRID":
		return r.ClTRID, true
	case "command":
		return r.Command, true
	case "object":
		return r.Object, true
	case "transferOp":
		return r.TransferOp, true
	case "pollOp":
		return r.PollOp, true
	case "msgID":
		return r.MsgID, true
	}
	return "", false
}

// Selection is the fixture and step chosen for one request.
type Selection struct {
	fx   *compiled
	step int // 0-based
}

// Name returns the selected fixture's name.
func (s Selection) Name() string { return s.fx.name }

// Step returns the 0-based step index.
func (s Selection) Step() int { return s.step }

// Effect reports whether the fixture runs the core handler first.
func (s Selection) Effect() bool { return s.fx.effect }

func globMatch(pattern, v string) bool {
	ok, err := path.Match(pattern, v)
	return err == nil && ok
}

// matches reports whether all non-occurrence keys hold, cheapest check first.
func (c *compiled) matches(req Request) bool {
	if c.command != "" && c.command != req.Command && !globMatch(c.command, req.Command) {
		return false
	}
	if c.object != "" && c.object != req.Object {
		return false
	}
	if c.login != "" && c.login != req.Login {
		return false
	}
	for _, e := range c.extensions {
		if !slices.Contains(req.ExtNS, e) {
			return false
		}
	}
	if c.id != "" {
		if !slices.ContainsFunc(req.IDs, func(v string) bool { return globMatch(c.id, v) }) {
			return false
		}
	}
	return true
}

// Select picks the first fully matching fixture in file order (D-02). It increments, inside one critical section of cs,
// the counter (fixture index, key) of EVERY fixture whose non-occurrence keys match (D-03), then applies
// occurrence and sequence rules. ok is false when nothing matches or every match is exhausted (D-04 fall-through).
func (s *Set) Select(req Request, cs *Counters, key string) (sel Selection, ok bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for i := range s.fixtures {
		f := &s.fixtures[i]
		if !f.matches(req) {
			continue
		}
		n := cs.incLocked(i, key)
		if ok { // keep counting later fixtures; first full match already won
			continue
		}
		switch {
		case f.occurrence > 0:
			if n != f.occurrence {
				continue
			}
			sel, ok = Selection{fx: f, step: 0}, true
		case f.sequence:
			if n > len(f.steps) {
				continue // exhausted: fall through (D-04)
			}
			sel, ok = Selection{fx: f, step: n - 1}, true
		default: // respond: repeats
			sel, ok = Selection{fx: f, step: 0}, true
		}
	}
	return sel, ok
}
