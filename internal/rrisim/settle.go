package rrisim

import (
	"errors"
	"sort"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

// ErrNegativeDuration is returned when AdvanceBy would move the clock back.
var ErrNegativeDuration = errors.New("negative duration")

// settleLocked applies time-driven state changes; the caller holds the write
// lock. Failed domains past their deadline and redemption domains past their
// end are removed (names are free immediately; LOW-confidence ledger
// decision). The outcome depends only on now, not on how time got there.
func (r *Registry) settleLocked(now time.Time) {
	type event struct {
		t     time.Time
		order int // 0 AuthInfo1 expiry, 1 AuthInfo2 expiry, 2 domain removal
		name  string
	}
	var evs []event
	for k, d := range r.domains {
		if d.AuthInfo1 != nil && !d.AuthInfo1.Expires.IsZero() && !d.AuthInfo1.Expires.After(now) {
			evs = append(evs, event{d.AuthInfo1.Expires, 0, k})
		}
		if d.AuthInfo2 != nil && !d.AuthInfo2.Expires.IsZero() && !d.AuthInfo2.Expires.After(now) {
			evs = append(evs, event{d.AuthInfo2.Expires, 1, k})
		}
		switch d.Status {
		case StatusFailed:
			if !d.FailedDeadline.IsZero() && !d.FailedDeadline.After(now) {
				evs = append(evs, event{d.FailedDeadline, 2, k})
			}
		case StatusRedemption:
			if !d.RedemptionEnd.After(now) {
				evs = append(evs, event{d.RedemptionEnd, 2, k})
			}
		}
	}
	// Chronological order makes the outcome independent of the step size.
	sort.Slice(evs, func(i, j int) bool {
		a, b := evs[i], evs[j]
		if !a.t.Equal(b.t) {
			return a.t.Before(b.t)
		}
		if a.order != b.order {
			return a.order < b.order
		}
		return a.name < b.name
	})
	for _, e := range evs {
		d, ok := r.domains[e.name]
		if !ok {
			continue
		}
		if e.order == 2 {
			delete(r.domains, e.name)
			continue
		}
		if e.order == 0 {
			d.AuthInfo1 = nil
		} else {
			d.AuthInfo2 = nil
		}
		if d.Sponsor != "" && !d.Transit {
			r.enqueueLocked(d.Sponsor, "authinfoexpire", e.t, d.Name, d.ACE, KV{"Authinfoexpire", ts(e.t)})
		}
	}
}

// Settle applies time-driven changes at the current virtual time.
func (r *Registry) Settle() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settleLocked(r.Now())
	return nil
}

// AdvanceBy advances the virtual clock by an offset spec ("30d", "1M") and
// settles. Bad specs return the simtime.ParseOffset error unchanged.
func (r *Registry) AdvanceBy(spec string) (time.Time, error) {
	off, err := simtime.ParseOffset(spec)
	if err != nil {
		return time.Time{}, err //nolint:wrapcheck // the admin API matches the "invalid offset" prefix to answer 400
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	target := off.Apply(now)
	if target.Before(now) {
		return time.Time{}, ErrNegativeDuration
	}
	r.cfg.Clock.Advance(target.Sub(now))
	r.settleLocked(r.Now())
	return r.Now(), nil
}

// SetClock sets the virtual clock (backwards allowed, removed domains stay
// removed) and settles.
func (r *Registry) SetClock(t time.Time) (time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg.Clock.Set(t)
	r.settleLocked(r.Now())
	return r.Now(), nil
}

var zeroTime time.Time
