package seed

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Offset is a calendar-aware duration: Months are added with store.AddMonths (month-end clamp, D-07), then Dur.
type Offset struct {
	Months int
	Dur    time.Duration
}

var (
	shorthandRe = regexp.MustCompile(`^([+-]?)(\d+)(y|mo|min|m|d|h)$`)
	unsignedRe  = regexp.MustCompile(`^\d+(y|mo|min|m|d|h)$`)
)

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
func (o Offset) Apply(t time.Time) time.Time { return store.AddMonths(t, o.Months).Add(o.Dur) }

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
