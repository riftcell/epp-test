package replay

import (
	"encoding/xml"
	"regexp"
	"strings"
	"time"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

var (
	dtRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
	dRe  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// shiftValue shifts an RFC 3339 date-time (or a date-only value) by d, keeping the
// offset form and fraction digits. ok is false when v is not a date or d is zero.
func shiftValue(v string, d time.Duration) (string, bool) {
	if d == 0 {
		return v, false
	}
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return v, false
	}
	lead := v[:strings.Index(v, trimmed)]
	trail := v[len(lead)+len(trimmed):]
	if m := dtRe.FindStringSubmatch(trimmed); m != nil {
		t, err := time.Parse(time.RFC3339Nano, trimmed)
		if err != nil {
			return v, false
		}
		layout := "2006-01-02T15:04:05"
		if n := len(m[2]); n > 1 {
			layout += "." + strings.Repeat("0", n-1)
		}
		if m[3] == "Z" {
			layout += "Z07:00"
		} else {
			layout += "-07:00"
		}
		return lead + t.Add(d).In(t.Location()).Format(layout) + trail, true
	}
	if dRe.MatchString(trimmed) {
		t, err := time.Parse("2006-01-02", trimmed)
		if err != nil {
			return v, false
		}
		return lead + t.AddDate(0, 0, int(d/(24*time.Hour))).Format("2006-01-02") + trail, true
	}
	return v, false
}

// recordingStart returns the recording start: header started, else the earliest
// date-time of the first response that has one, else the zero time.
func recordingStart(rec *record.Recording) time.Time {
	if rec.Started != "" {
		if t, err := time.Parse(time.RFC3339, rec.Started); err == nil {
			return t.UTC()
		}
	}
	for _, ex := range rec.Exchanges {
		var found []time.Time
		observe := func(v string) {
			if t, ok := parseDT(v); ok {
				found = append(found, t)
			}
		}
		rw := record.Rewriter{
			Text: func(_ []xml.Name, v string) (string, bool) { observe(v); return "", false },
			Attr: func(_ []xml.Name, _ xml.Name, v string) (string, bool) { observe(v); return "", false },
		}
		if _, err := rw.Apply([]byte(ex.Response)); err != nil || len(found) == 0 {
			continue
		}
		earliest := found[0]
		for _, t := range found[1:] {
			if t.Before(earliest) {
				earliest = t
			}
		}
		return earliest.UTC()
	}
	return time.Time{}
}

func parseDT(v string) (time.Time, bool) {
	s := strings.TrimSpace(v)
	if !dtRe.MatchString(s) {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}
