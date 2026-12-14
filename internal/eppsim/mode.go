package eppsim

import (
	"fmt"
	"strings"
)

// Mode selects how a Server dispatches commands.
type Mode string

const (
	// ModeStateful is the default since v1.3: a per-connection EPP session state machine.
	ModeStateful Mode = "stateful"
	// ModeStateless reproduces the v1.2.2 handler byte for byte.
	ModeStateless Mode = "stateless"
)

// ParseMode parses a mode name. The empty string is an error; callers resolve the
// default (New maps an empty Config.Mode to ModeStateful).
func ParseMode(s string) (Mode, error) {
	switch Mode(strings.TrimSpace(s)) {
	case ModeStateful:
		return ModeStateful, nil
	case ModeStateless:
		return ModeStateless, nil
	}
	return "", fmt.Errorf("invalid mode %q: must be stateful or stateless", s)
}
