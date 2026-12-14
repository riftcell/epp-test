package eppsim

import "fmt"

// ClockMode selects how the virtual clock advances (D-01).
type ClockMode string

const (
	// ClockFrozen moves only via Advance/Set (default, Phase 9 D-06).
	ClockFrozen ClockMode = "frozen"
	// ClockRunning is ClockStart plus real elapsed time since New, plus any Advance offset.
	ClockRunning ClockMode = "running"
)

// ParseClockMode parses a clock mode name; "" is an error (callers resolve the default), like ParseStateScope.
func ParseClockMode(s string) (ClockMode, error) {
	switch ClockMode(s) {
	case ClockFrozen:
		return ClockFrozen, nil
	case ClockRunning:
		return ClockRunning, nil
	default:
		return "", fmt.Errorf("invalid clock mode %q: must be frozen or running", s)
	}
}
