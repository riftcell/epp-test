package seed

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

// Offset is a calendar-aware duration; the grammar lives in simtime.
type Offset = simtime.Offset

var unsignedRe = regexp.MustCompile(`^\d+(y|mo|min|m|d|h)$`)

// ParseOffset parses a signed offset; see simtime.ParseOffset.
func ParseOffset(s string) (Offset, error) { return simtime.ParseOffset(s) } //nolint:wrapcheck // callers match the "invalid offset" message prefix to answer 400

// DateSpec is a seed date: absolute RFC 3339 / YYYY-MM-DD, or a signed offset from the clock start.
type DateSpec string

// Resolve returns the instant (UTC, second precision). An empty spec returns the zero time.
func (d DateSpec) Resolve(start time.Time) (time.Time, error) {
	s := strings.TrimSpace(string(d))
	if s == "" {
		return time.Time{}, nil
	}
	if s[0] == '+' || s[0] == '-' {
		o, err := ParseOffset(s)
		if err != nil {
			return time.Time{}, err
		}
		return o.Apply(start.UTC()).Truncate(time.Second), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Truncate(time.Second), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	if _, err := time.ParseDuration(s); err == nil || unsignedRe.MatchString(s) {
		return time.Time{}, fmt.Errorf("invalid date %q: relative dates need a leading + or -", s)
	}
	return time.Time{}, errors.New("invalid date " + strconv.Quote(s) + ": use RFC 3339, YYYY-MM-DD or a signed offset such as +1y")
}
