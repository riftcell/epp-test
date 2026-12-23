package fault

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

// DelaySpec is a fixed delay (Min == Max) or an inclusive range drawn per use.
type DelaySpec struct {
	Min, Max time.Duration
}

// ParseDelaySpec parses "500ms" (fixed) or "50ms-500ms" (range). An empty string yields the
// zero spec. Errors are prefixed with field.
func ParseDelaySpec(field, s string) (DelaySpec, error) {
	if s == "" {
		return DelaySpec{}, nil
	}
	d, err := time.ParseDuration(s)
	if err == nil {
		if d < 0 {
			return DelaySpec{}, fmt.Errorf("%s: negative delay %q", field, s)
		}
		return DelaySpec{Min: d, Max: d}, nil
	}
	firstErr := err
	for i := 1; i < len(s); i++ {
		if s[i] != '-' {
			continue
		}
		lo, errLo := time.ParseDuration(s[:i])
		hi, errHi := time.ParseDuration(s[i+1:])
		if errLo != nil || errHi != nil || lo < 0 || hi < 0 {
			continue
		}
		if hi < lo {
			return DelaySpec{}, fmt.Errorf("%s: range %q has max below min", field, s)
		}
		return DelaySpec{Min: lo, Max: hi}, nil
	}
	return DelaySpec{}, fmt.Errorf("%s: %w", field, firstErr)
}

// IsRange reports whether the spec draws from a range.
func (d DelaySpec) IsRange() bool { return d.Max > d.Min }

// Draw returns the delay. A fixed delay is returned without consuming randomness.
func (d DelaySpec) Draw(r *rand.Rand) time.Duration {
	if !d.IsRange() || r == nil {
		return d.Min
	}
	return d.Min + time.Duration(r.Int64N(int64(d.Max-d.Min)+1))
}

// SplitSpec describes split_writes: write the response in chunks of Bytes, sleeping Delay between.
type SplitSpec struct {
	Bytes int
	Delay time.Duration
}

// ParseSplitWrites parses "<bytes>[,<delay>]". The bool is false for an empty string.
func ParseSplitWrites(field, s string) (SplitSpec, bool, error) {
	if s == "" {
		return SplitSpec{}, false, nil
	}
	nStr, dStr, hasDelay := strings.Cut(s, ",")
	n, err := strconv.Atoi(strings.TrimSpace(nStr))
	if err != nil {
		return SplitSpec{}, false, fmt.Errorf("%s: bytes %q: %w", field, nStr, err)
	}
	if n < 1 {
		return SplitSpec{}, false, fmt.Errorf("%s: bytes must be at least 1, got %d", field, n)
	}
	spec := SplitSpec{Bytes: n}
	if hasDelay {
		d, err := time.ParseDuration(strings.TrimSpace(dStr))
		if err != nil {
			return SplitSpec{}, false, fmt.Errorf("%s: %w", field, err)
		}
		if d < 0 {
			return SplitSpec{}, false, errors.New(field + ": delay must not be negative")
		}
		spec.Delay = d
	}
	return spec, true, nil
}
