// Package admin is the opt-in HTTP control listener of the EPP simulator (STATE-04): reset, clock control,
// read-only state, registry profile info (GET /info), poll enqueue and server-status control, plus an unauthenticated health probe.
package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/adminhttp"
	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/pkg/fault"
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
	EnqueueMessage(spec eppsim.MessageSpec) (eppsim.EnqueuedMessage, error)
	SetServerStatus(registrar, domain, status string) error
	ClearServerStatus(registrar, domain, status string) error
	LockDomain(registrar, domain string) error
	UnlockDomain(registrar, domain string) error
	SuspendDomain(registrar, domain string) error
	ReinstateDomain(registrar, domain string) error
	OpenVerificationCase(registrar, domain string, deactivation, deletion store.CaseDeadline) (store.VerificationCase, error)
	ReportVerificationCase(registrar, domain string) error
	CleanupContacts(registrar string) (map[string][]string, error)
	ApprovePending(registrar, domain string) error
	DenyPending(registrar, domain string) error
	ProfileInfo() profile.Info
	Metrics() []byte
	FaultProfile() fault.FaultProfile
	SetFaultProfile(p fault.FaultProfile) error
	ClearFaultProfile()
	ResetRegistrar(clID string) error
	Settle() error
	Sessions() eppsim.SessionInfo
	SetPassword(clID, pw string) error
}

var _ Controller = (*eppsim.Server)(nil)

// Options configures the handler. Token "" disables auth (allowed only on loopback, see ValidateBind).
type Options struct {
	Token   string
	MaxBody int64  // default 1 << 20
	CAPEM   []byte // generated CA certificate served on GET /ca.pem; empty means 404
	// Logf is the log sink; nil means the global log.Printf.
	Logf func(format string, args ...any)
	// MetricsHandler, when non-nil, serves GET /metrics instead of Controller.Metrics() text. The binary
	// injects a Prometheus handler here; the in-process simulator leaves it nil so it links no Prometheus code.
	MetricsHandler http.Handler
}

type handler struct {
	c        Controller
	hh       *adminhttp.Helper
	ca       []byte
	logf     func(format string, args ...any)
	metricsH http.Handler
	maxBody  int64
}

// New returns the admin handler. /healthz is always open; every other route needs the bearer token when set.
func New(c Controller, o Options) http.Handler {
	hh := adminhttp.NewHelper(adminhttp.Options{Token: o.Token, MaxBody: o.MaxBody, Logf: o.Logf})
	logf := o.Logf
	if logf == nil {
		logf = log.Printf
	}
	h := &handler{c: c, hh: hh, maxBody: hh.Maxbody(), ca: o.CAPEM, logf: logf, metricsH: o.MetricsHandler}
	rs := make([]adminhttp.Route, len(routes))
	for i, rt := range routes {
		rs[i] = adminhttp.Route{Pattern: rt.pattern, Open: rt.open, Fn: rt.fn(h)}
	}
	return adminhttp.Mux(hh, rs)
}

// route is one admin endpoint; open routes skip the bearer token.
type route struct {
	pattern string
	open    bool
	fn      func(*handler) http.HandlerFunc
}

var routes = []route{
	{"GET /healthz", true, func(h *handler) http.HandlerFunc { return h.healthz }},
	{"POST /reset", false, func(h *handler) http.HandlerFunc { return h.reset }},
	{"POST /clock/advance", false, func(h *handler) http.HandlerFunc { return h.advance }},
	{"POST /clock/set", false, func(h *handler) http.HandlerFunc { return h.setClock }},
	{"GET /state", false, func(h *handler) http.HandlerFunc { return h.state }},
	{"GET /metrics", false, func(h *handler) http.HandlerFunc { return h.metrics }},
	{"GET /info", false, func(h *handler) http.HandlerFunc { return h.info }},
	{"POST /poll/enqueue", false, func(h *handler) http.HandlerFunc { return h.enqueue }},
	{"POST /status", false, func(h *handler) http.HandlerFunc { return h.status }},
	{"POST /domain/lock", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("lock", h.c.LockDomain)
	}},
	{"POST /domain/unlock", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("unlock", h.c.UnlockDomain)
	}},
	{"POST /domain/suspend", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("suspend", h.c.SuspendDomain)
	}},
	{"POST /domain/reinstate", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("reinstate", h.c.ReinstateDomain)
	}},
	{"POST /domain/verification/open", false, func(h *handler) http.HandlerFunc { return h.openVerification }},
	{"POST /domain/verification/report", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("report", h.c.ReportVerificationCase)
	}},
	{"POST /pending/approve", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("approve", h.c.ApprovePending)
	}},
	{"POST /pending/deny", false, func(h *handler) http.HandlerFunc {
		return h.domainAction("deny", h.c.DenyPending)
	}},
	{"POST /contacts/cleanup", false, func(h *handler) http.HandlerFunc { return h.cleanupContacts }},
	{"GET /faults", false, func(h *handler) http.HandlerFunc { return h.getFaults }},
	{"PUT /faults", false, func(h *handler) http.HandlerFunc { return h.putFaults }},
	{"DELETE /faults", false, func(h *handler) http.HandlerFunc { return h.deleteFaults }},
	{"POST /settle", false, func(h *handler) http.HandlerFunc { return h.settle }},
	{"GET /sessions", false, func(h *handler) http.HandlerFunc { return h.sessions }},
	{"PUT /auth/{clID}", false, func(h *handler) http.HandlerFunc { return h.setPassword }},
	{"GET /ca.pem", false, func(h *handler) http.HandlerFunc { return h.caPEM }},
}

// Routes lists the registered route patterns in table order.
func Routes() []string {
	rs := make([]adminhttp.Route, len(routes))
	for i, rt := range routes {
		rs[i] = adminhttp.Route{Pattern: rt.pattern}
	}
	return adminhttp.Patterns(rs)
}

func (h *handler) writeJSON(w http.ResponseWriter, status int, v any) { h.hh.WriteJSON(w, status, v) }

func msg(err error) map[string]string { return adminhttp.Msg(err) }

// writeErr maps control errors to HTTP statuses (D-15..D-17). Unknown errors never leak internals.
func (h *handler) writeErr(w http.ResponseWriter, err error) {
	var se *eppsim.SeedError
	var storeErr *store.Error
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &mbe):
		h.writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
	case errors.As(err, &se):
		h.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid seed", "details": details(se.Err)})
	case errors.Is(err, eppsim.ErrStateless), errors.Is(err, eppsim.ErrConnectionScope):
		h.writeJSON(w, http.StatusConflict, msg(err))
	case errors.Is(err, eppsim.ErrRegistrarScopeRequired), errors.Is(err, eppsim.ErrStrictAuthOff):
		h.writeJSON(w, http.StatusConflict, msg(err))
	case errors.Is(err, eppsim.ErrEmptyPassword), errors.Is(err, eppsim.ErrEmptyLoginID):
		h.writeJSON(w, http.StatusBadRequest, msg(err))
	case errors.Is(err, eppsim.ErrNeedRegistrar), errors.Is(err, eppsim.ErrNegativeDuration):
		h.writeJSON(w, http.StatusBadRequest, msg(err))
	case strings.HasPrefix(err.Error(), "invalid offset"):
		h.writeJSON(w, http.StatusBadRequest, msg(err))
	case errors.As(err, &storeErr):
		h.writeStoreErr(w, storeErr)
	default:
		h.logf("admin: internal error: %v", err)
		h.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func (h *handler) writeStoreErr(w http.ResponseWriter, e *store.Error) {
	switch e.Kind { //nolint:exhaustive // everything else is an internal error
	case store.KindNotFound:
		h.writeJSON(w, http.StatusNotFound, msg(e))
	case store.KindPolicy, store.KindProhibited:
		h.writeJSON(w, http.StatusConflict, msg(e))
	case store.KindLimit:
		h.writeJSON(w, http.StatusConflict, map[string]string{"error": "poll queue is full"})
	case store.KindMissing, store.KindSyntax:
		h.writeJSON(w, http.StatusBadRequest, msg(e))
	default:
		h.logf("admin: internal store error: %v", e)
		h.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func nowBody(t time.Time) map[string]string { return adminhttp.NowBody(t) }

func details(err error) []string { return adminhttp.Details(err) }

func (h *handler) badRequest(w http.ResponseWriter, text string) { h.hh.BadRequest(w, text) }

// decode reads a size-limited JSON body with unknown fields rejected.
func (h *handler) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return h.hh.Decode(w, r, v, h.writeErr)
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) { h.hh.Healthz(w, r) }

func (h *handler) reset(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBody))
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if registrar := r.URL.Query().Get("registrar"); registrar != "" {
		if len(bytes.TrimSpace(body)) > 0 {
			h.badRequest(w, "a seed body cannot be combined with registrar: there is one shared baseline")
			return
		}
		if err := h.c.ResetRegistrar(registrar); err != nil {
			h.writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		err = h.c.Reset()
	} else {
		sd, perr := seed.Parse("request body", body)
		if perr != nil {
			h.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid seed", "details": details(perr)})
			return
		}
		err = h.c.ResetWithSeed(sd)
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{"status": "reset", "now": h.c.Now().Format(time.RFC3339)})
}

func (h *handler) advance(w http.ResponseWriter, r *http.Request) {
	h.hh.Advance(h.c, h.writeErr)(w, r)
}

func (h *handler) setClock(w http.ResponseWriter, r *http.Request) {
	h.hh.SetClock(h.c, h.writeErr)(w, r)
}

// info reports the active registry profile, its provenance label and rule counts.
func (h *handler) info(w http.ResponseWriter, _ *http.Request) {
	h.writeJSON(w, http.StatusOK, h.c.ProfileInfo())
}

func (h *handler) state(w http.ResponseWriter, r *http.Request) {
	st, err := h.c.State(r.URL.Query().Get("registrar"))
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, st)
}

func (h *handler) enqueue(w http.ResponseWriter, r *http.Request) {
	var req eppsim.MessageSpec
	if !h.decode(w, r, &req) {
		return
	}
	if req.Registrar == "" || req.Msg == "" {
		h.badRequest(w, "registrar and msg are required")
		return
	}
	m, err := h.c.EnqueueMessage(req)
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{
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
		h.badRequest(w, "domain and status are required")
		return
	}
	var err error
	switch req.Op {
	case "set":
		err = h.c.SetServerStatus(req.Registrar, req.Domain, req.Status)
	case "clear":
		err = h.c.ClearServerStatus(req.Registrar, req.Domain, req.Status)
	default:
		h.badRequest(w, `op must be "set" or "clear"`)
		return
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// domainAction builds the handler of a registry lock/suspend route: body {registrar, domain}, answer
// {registrar, domain, action}.
func (h *handler) domainAction(action string, fn func(registrar, domain string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Registrar string `json:"registrar"`
			Domain    string `json:"domain"`
		}
		if !h.decode(w, r, &req) {
			return
		}
		if req.Domain == "" {
			h.badRequest(w, "domain is required")
			return
		}
		if err := fn(req.Registrar, req.Domain); err != nil {
			h.writeErr(w, err)
			return
		}
		h.writeJSON(w, http.StatusOK, map[string]string{"registrar": req.Registrar, "domain": req.Domain, "action": action})
	}
}

// openVerification opens a verification case. Each deadline is an RFC 3339 time or an offset such as 10d or 36h;
// both empty selects the profile defaults.
func (h *handler) openVerification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Registrar    string `json:"registrar"`
		Domain       string `json:"domain"`
		Deactivation string `json:"deactivation"`
		Deletion     string `json:"deletion"`
	}
	if !h.decode(w, r, &req) {
		return
	}
	if req.Domain == "" {
		h.badRequest(w, "domain is required")
		return
	}
	deact, err := parseCaseDeadline(req.Deactivation)
	if err != nil {
		h.writeErr(w, err)
		return
	}
	del, err := parseCaseDeadline(req.Deletion)
	if err != nil {
		h.writeErr(w, err)
		return
	}
	vc, err := h.c.OpenVerificationCase(req.Registrar, req.Domain, deact, del)
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{
		"domain":       req.Domain,
		"opened":       vc.Opened.UTC().Format(time.RFC3339),
		"deactivation": vc.Deactivate.UTC().Format(time.RFC3339),
		"deletion":     vc.Delete.UTC().Format(time.RFC3339),
	})
}

// parseCaseDeadline reads a deadline string: empty is unset, an RFC 3339 time is absolute, anything else is an
// offset in days, hours or minutes.
func parseCaseDeadline(s string) (store.CaseDeadline, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return store.CaseDeadline{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return store.CaseDeadline{At: t.UTC()}, nil
	}
	off, err := seed.ParseOffset(s)
	if err != nil {
		return store.CaseDeadline{}, err //nolint:wrapcheck // parse error is already descriptive
	}
	if off.Months != 0 || off.Dur <= 0 {
		return store.CaseDeadline{}, fmt.Errorf("invalid offset %q: a deadline must be a positive duration in d, h or min, or an RFC 3339 time", s)
	}
	return store.CaseDeadline{After: off.Dur}, nil
}

// cleanupContacts runs contact cleanup. The body is optional ({registrar}); the answer is {deleted: {sponsor: [ids]}}
// with an empty map when nothing was deleted.
func (h *handler) cleanupContacts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Registrar string `json:"registrar"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, h.maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			h.writeErr(w, err)
		} else {
			h.badRequest(w, "invalid JSON body: "+err.Error())
		}
		return
	}
	deleted, err := h.c.CleanupContacts(req.Registrar)
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if deleted == nil {
		deleted = map[string][]string{}
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

// metrics serves the Prometheus text exposition.
func (h *handler) metrics(w http.ResponseWriter, r *http.Request) {
	if h.metricsH != nil {
		h.metricsH.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", metrics.ContentType)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(h.c.Metrics()); err != nil {
		h.logf("admin: write metrics: %v", err)
	}
}
