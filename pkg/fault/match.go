package fault

import (
	"path"
	"strings"
)

// commandNames lists the classified EPP command names that per_op match patterns and
// fault_mismatch can target by name. Kept in sync with internal/eppsim/command.CommandNames
// (equality is tested there). login, logout and hello are intentionally absent (D-05).
var commandNames = []string{
	"domain:check", "domain:info", "domain:create", "domain:update", "domain:delete", "domain:renew", "domain:transfer",
	"contact:check", "contact:info", "contact:create", "contact:update", "contact:delete", "contact:renew", "contact:transfer",
	"host:check", "host:info", "host:create", "host:update", "host:delete", "host:renew", "host:transfer",
	"poll",
}

// CommandNames returns a copy of the command names recognised by name-based matching.
func CommandNames() []string {
	out := make([]string, len(commandNames))
	copy(out, commandNames)
	return out
}

// isCommandPattern reports whether p is "*" or a glob that matches at least one known command name.
func isCommandPattern(p string) bool {
	if p == "*" {
		return true
	}
	for _, n := range commandNames {
		if matchCommand(p, n) {
			return true
		}
	}
	return false
}

func validPart(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && r != '*' {
			return false
		}
	}
	return true
}

// matchCommand matches a glob pattern against a command name side by side.
// "*" matches every name. Otherwise pattern and name must have the same number of
// ':'-separated parts (1 or 2), each pattern side must match ^[a-z*]+$, and each side is
// compared with path.Match (only '*' can occur, so path.ErrBadPattern cannot arise).
func matchCommand(pattern, name string) bool {
	if pattern == "*" {
		return true
	}
	pp := strings.Split(pattern, ":")
	np := strings.Split(name, ":")
	if len(pp) != len(np) || len(pp) > 2 {
		return false
	}
	for i := range pp {
		if !validPart(pp[i]) {
			return false
		}
		ok, err := path.Match(pp[i], np[i])
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// ruleMatches applies D-03: name-based when name != "" and pattern is a recognised
// command pattern, else the v1.2.x strings.Contains(raw, pattern). Empty pattern never matches.
func ruleMatches(pattern, name, raw string) bool {
	if pattern == "" {
		return false
	}
	if name != "" && isCommandPattern(pattern) {
		return matchCommand(pattern, name)
	}
	return strings.Contains(raw, pattern)
}
