// Package admin is the opt-in HTTP control listener of the EPP simulator (STATE-04): reset, clock control,
// read-only state, registry profile info (GET /info), poll enqueue and server-status control, plus an unauthenticated health probe.
package admin

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Controller is the control surface the admin API drives; *eppsim.Server implements it (D-20).
type Controller interface {
	Reset() error
	ResetWithSeed(sd *seed.Seed) error
	Now() time.Time
	AdvanceBy(spec string) (time.Time, error)
	SetClock(t time.Time) (time.Time, error)
	State(registrar string) (*seed.Seed, error)
	Enqueue(clID, text, resData string) (eppsim.EnqueuedMessage, error)
	SetServerStatus(registrar, domain, status string) error
	ClearServerStatus(registrar, domain, status string) error
	ProfileInfo() profile.Info
	Metrics() []byte
}

var _ Controller = (*eppsim.Server)(nil)

// Options configures the handler. Token "" disables auth (allowed only on loopback, see ValidateBind).
type Options struct {
	Token   string
	MaxBody int64 // default 1 << 20
}

const defaultMaxBody int64 = 1 << 20

type handler struct {
	c       Controller
	maxBody int64
}

// New returns the admin handler. /healthz is always open; every other route needs the bearer token when set.
func New(c Controller, o Options) http.Handler {
	h := &handler{c: c, maxBody: o.MaxBody}
	if h.maxBody <= 0 {
		h.maxBody = defaultMaxBody
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.Handle("POST /reset", auth(o.Token, h.reset))
	mux.Handle("POST /clock/advance", auth(o.Token, h.advance))
	mux.Handle("POST /clock/set", auth(o.Token, h.setClock))
	mux.Handle("GET /state", auth(o.Token, h.state))
	mux.Handle("GET /metrics", auth(o.Token, h.metrics))
	mux.Handle("GET /info", auth(o.Token, h.info))
	mux.Handle("POST /poll/enqueue", auth(o.Token, h.enqueue))
	mux.Handle("POST /status", auth(o.Token, h.status))
	return mux
}

// auth enforces "Authorization: Bearer <token>" with a constant-time compare of fixed-length digests.
func auth(token string, next http.HandlerFunc) http.Handler {
	if token == "" {
		return next
	}
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		hdr := r.Header.Get("Authorization")
		ok := false
		if strings.HasPrefix(hdr, prefix) {
			got := sha256.Sum256([]byte(hdr[len(prefix):]))
			ok = subtle.ConstantTimeCompare(got[:], want[:]) == 1
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		log.Printf("admin: write response: %v", err)
	}
}

func msg(err error) map[string]string { return map[string]string{"error": err.Error()} }

// writeErr maps control errors to HTTP statuses (D-15..D-17). Unknown errors never leak internals.
func writeErr(w http.ResponseWriter, err error) {
	var se *eppsim.SeedError
	var storeErr *store.Error
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &mbe):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
	case errors.As(err, &se):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid seed", "details": details(se.Err)})
	case errors.Is(err, eppsim.ErrStateless), errors.Is(err, eppsim.ErrConnectionScope):
		writeJSON(w, http.StatusConflict, msg(err))
	case errors.Is(err, eppsim.ErrNeedRegistrar), errors.Is(err, eppsim.ErrNegativeDuration):
		writeJSON(w, http.StatusBadRequest, msg(err))
	case strings.HasPrefix(err.Error(), "invalid offset"):
		writeJSON(w, http.StatusBadRequest, msg(err))
	case errors.As(err, &storeErr):
		writeStoreErr(w, storeErr)
	default:
		log.Printf("admin: internal error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func writeStoreErr(w http.ResponseWriter, e *store.Error) {
	switch e.Kind { //nolint:exhaustive // everything else is an internal error
	case store.KindNotFound:
		writeJSON(w, http.StatusNotFound, msg(e))
	case store.KindPolicy, store.KindProhibited:
		writeJSON(w, http.StatusConflict, msg(e))
	case store.KindLimit:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "poll queue is full"})
	case store.KindMissing, store.KindSyntax:
		writeJSON(w, http.StatusBadRequest, msg(e))
	default:
		log.Printf("admin: internal store error: %v", e)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

// details flattens an errors.Join into one string per error.
func details(err error) []string {
	if j, ok := err.(interface{ Unwrap() []error }); ok { //nolint:errorlint // joined errors are not wrapped chains
		var out []string
		for _, e := range j.Unwrap() {
			out = append(out, e.Error())
		}
		return out
	}
	return []string{err.Error()}
}

func badRequest(w http.ResponseWriter, text string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": text})
}

// decode reads a size-limited JSON body with unknown fields rejected.
func (h *handler) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, h.maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, err)
		} else {
			badRequest(w, "invalid JSON body: "+err.Error())
		}
		return false
	}
	return true
}

func (h *handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) reset(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBody))
	if err != nil {
		writeErr(w, err)
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		err = h.c.Reset()
	} else {
		sd, perr := seed.Parse("request body", body)
		if perr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid seed", "details": details(perr)})
			return
		}
		err = h.c.ResetWithSeed(sd)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset", "now": h.c.Now().Format(time.RFC3339)})
}

func nowBody(t time.Time) map[string]string { return map[string]string{"now": t.Format(time.RFC3339)} }

func (h *handler) advance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Duration string `json:"duration"`
	}
	if r.ContentLength != 0 && !h.decode(w, r, &req) {
		return
	}
	spec := req.Duration
	if by := r.URL.Query().Get("by"); by != "" {
		spec = by
	}
	if spec == "" {
		badRequest(w, `duration is required: {"duration":"36h"} or ?by=+1y`)
		return
	}
	t, err := h.c.AdvanceBy(spec)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nowBody(t))
}

func (h *handler) setClock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Time string `json:"time"`
	}
	if !h.decode(w, r, &req) {
		return
	}
	t, err := time.Parse(time.RFC3339, req.Time)
	if err != nil {
		badRequest(w, "time must be RFC 3339, e.g. 2027-01-01T00:00:00Z")
		return
	}
	got, err := h.c.SetClock(t)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nowBody(got))
}

// info reports the active registry profile, its provenance label and rule counts.
func (h *handler) info(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.c.ProfileInfo())
}

func (h *handler) state(w http.ResponseWriter, r *http.Request) {
	st, err := h.c.State(r.URL.Query().Get("registrar"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *handler) enqueue(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Registrar string `json:"registrar"`
		Msg       string `json:"msg"`
	}
	if !h.decode(w, r, &req) {
		return
	}
	if req.Registrar == "" || req.Msg == "" {
		badRequest(w, "registrar and msg are required")
		return
	}
	m, err := h.c.Enqueue(req.Registrar, req.Msg, "")
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"registrar": m.Registrar,
		"id":        m.ID,
		"qDate":     m.QDate.Format(time.RFC3339),
		"msg":       m.Text,
	})
}

func (h *handler) status(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Registrar string `json:"registrar"`
		Domain    string `json:"domain"`
		Status    string `json:"status"`
		Op        string `json:"op"`
	}
	if !h.decode(w, r, &req) {
		return
	}
	if req.Domain == "" || req.Status == "" {
		badRequest(w, "domain and status are required")
		return
	}
	var err error
	switch req.Op {
	case "set":
		err = h.c.SetServerStatus(req.Registrar, req.Domain, req.Status)
	case "clear":
		err = h.c.ClearServerStatus(req.Registrar, req.Domain, req.Status)
	default:
		badRequest(w, `op must be "set" or "clear"`)
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// metrics serves the Prometheus text exposition.
func (h *handler) metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", metrics.ContentType)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(h.c.Metrics()); err != nil {
		log.Printf("admin: write metrics: %v", err)
	}
}
