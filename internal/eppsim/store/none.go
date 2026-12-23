package store

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// DurationNone is the sentinel for the literal "none" in flags, env vars, profile files and options: the
// lifecycle duration is off. It is math.MinInt64 nanoseconds, not -1, so no realistic literal collides with it.
const DurationNone = time.Duration(math.MinInt64)

// ParseDurationNone parses "none" (case-insensitive, trimmed) as DurationNone and anything else with
// time.ParseDuration. Negative values other than none are returned as parsed; callers reject them with their own message.
func ParseDurationNone(s string) (time.Duration, error) {
	t := strings.TrimSpace(s)
	if strings.EqualFold(t, "none") {
		return DurationNone, nil
	}
	d, err := time.ParseDuration(t)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: want a duration such as 5h or 30m, or none", s)
	}
	return d, nil
}

// FormatDuration renders DurationNone as "none" and every other value with Duration.String.
func FormatDuration(d time.Duration) string {
	if d == DurationNone {
		return "none"
	}
	return d.String()
}

// noneToZero maps the none sentinel to 0 (feature off) and leaves every other value alone.
func noneToZero(d time.Duration) time.Duration {
	if d == DurationNone {
		return 0
	}
	return d
}
