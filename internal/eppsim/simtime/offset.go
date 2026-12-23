package simtime

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Offset is a calendar-aware duration: Months are added with AddMonths (month-end clamp, D-07), then Dur.
type Offset struct {
	Months int
	Dur    time.Duration
}

var shorthandRe = regexp.MustCompile(`^([+-]?)(\d+)(y|mo|min|m|d|h)$`)

// ParseOffset parses y (years = 12 months), m or mo (months), d (24h days), h (hours), min (minutes) as a single
// signed term; anything else goes to time.ParseDuration, where m means minutes (so "1h30m" is 90 minutes).
// Locked decision (Phase 12 post-research #2): "+30m" is 30 MONTHS.
func ParseOffset(s string) (Offset, error) {
	bad := fmt.Errorf("invalid offset %q: use a signed number with y (years), m or mo (months), d (days), h (hours), min (minutes), e.g. +1y, -30d, +6m, or a Go duration such as 1h30m", s)
	if m := shorthandRe.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return Offset{}, bad
		}
		if m[1] == "-" {
			n = -n
		}
		switch m[3] {
		case "y":
			return Offset{Months: n * 12}, nil
		case "m", "mo":
			return Offset{Months: n}, nil
		case "d":
			return Offset{Dur: time.Duration(n) * 24 * time.Hour}, nil
		case "h":
			return Offset{Dur: time.Duration(n) * time.Hour}, nil
		default: // min
			return Offset{Dur: time.Duration(n) * time.Minute}, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return Offset{}, bad
	}
	return Offset{Dur: d}, nil
}

// Apply returns t shifted by o.
func (o Offset) Apply(t time.Time) time.Time { return AddMonths(t, o.Months).Add(o.Dur) }

// AddMonths adds n months, clamping the day to the last day of the target month and keeping the time of day (D-07).
// time.AddDate is not used directly because it overflows (Jan 31 + 1m = Mar 3).
func AddMonths(t time.Time, n int) time.Time {
	_, _, d := t.Date()
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}
