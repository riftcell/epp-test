package store

import (
	"strconv"
	"strings"
	"time"
)

// maxRegistrationMonths caps both the create period and the renew total (D-06, D-07).
const maxRegistrationMonths = 120

// AddMonths adds n months (exported for the seed offset grammar, Phase 12 D-03), clamping the day to the last day of the target month and keeping the
// time of day (D-07). time.AddDate is not used directly because it overflows (Jan 31 + 1m = Mar 3).
func AddMonths(t time.Time, n int) time.Time {
	_, _, d := t.Date()
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

// periodToMonths validates a domain:period (value and unit as sent) and returns months (D-07).
func periodToMonths(value, unit string) (int, error) {
	value, unit = strings.TrimSpace(value), strings.TrimSpace(unit)
	if unit == "" {
		unit = "y"
	}
	if unit != "y" && unit != "m" {
		return 0, errf(KindSyntax, unit, "period unit must be y or m")
	}
	if value == "" {
		return 12, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, errf(KindSyntax, value, "period must be an integer")
	}
	months := n
	if unit == "y" {
		if n < 1 || n > 10 {
			return 0, errf(KindPolicy, "domain:period", "period must be 1-10 years or 12-120 months")
		}
		months = n * 12
	} else if n < 12 || n > maxRegistrationMonths {
		return 0, errf(KindPolicy, "domain:period", "period must be 1-10 years or 12-120 months")
	}
	return months, nil
}

// checkCurExpDate compares the date part of a renew curExpDate with ex (D-06, OBJ-06).
func checkCurExpDate(sent string, ex time.Time) error {
	sent = strings.TrimSpace(sent)
	if sent == "" {
		return errf(KindMissing, "domain:curExpDate", "curExpDate is required")
	}
	date := sent
	if _, err := time.Parse("2006-01-02", sent); err != nil {
		if _, err2 := time.Parse(time.RFC3339, sent); err2 != nil {
			return errf(KindSyntax, sent, "curExpDate must be a date such as 2027-01-15")
		}
		date = sent[:10]
	}
	if date != ex.UTC().Format("2006-01-02") {
		return errf(KindPolicy, sent, "curExpDate does not match the current expiry date")
	}
	return nil
}
