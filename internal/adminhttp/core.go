package adminhttp

import (
	"net/http"
	"time"
)

// Clock is the clock surface the generic handlers drive.
type Clock interface {
	Now() time.Time
	AdvanceBy(spec string) (time.Time, error)
	SetClock(t time.Time) (time.Time, error)
}

// Healthz answers {"status":"ok"}.
func (h *Helper) Healthz(w http.ResponseWriter, _ *http.Request) {
	h.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// NowBody is the {"now": RFC 3339} answer of the clock routes.
func NowBody(t time.Time) map[string]string { return map[string]string{"now": t.Format(time.RFC3339)} }

// Advance serves POST /clock/advance: {"duration":"36h"} or ?by=+1y.
func (h *Helper) Advance(c Clock, onErr func(http.ResponseWriter, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Duration string `json:"duration"`
		}
		if r.ContentLength != 0 && !h.Decode(w, r, &req, onErr) {
			return
		}
		spec := req.Duration
		if by := r.URL.Query().Get("by"); by != "" {
			spec = by
		}
		if spec == "" {
			h.BadRequest(w, `duration is required: {"duration":"36h"} or ?by=+1y`)
			return
		}
		t, err := c.AdvanceBy(spec)
		if err != nil {
			onErr(w, err)
			return
		}
		h.WriteJSON(w, http.StatusOK, NowBody(t))
	}
}

// SetClock serves POST /clock/set: {"time": RFC 3339}.
func (h *Helper) SetClock(c Clock, onErr func(http.ResponseWriter, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Time string `json:"time"`
		}
		if !h.Decode(w, r, &req, onErr) {
			return
		}
		t, err := time.Parse(time.RFC3339, req.Time)
		if err != nil {
			h.BadRequest(w, "time must be RFC 3339, e.g. 2027-01-01T00:00:00Z")
			return
		}
		got, err := c.SetClock(t)
		if err != nil {
			onErr(w, err)
			return
		}
		h.WriteJSON(w, http.StatusOK, NowBody(got))
	}
}
