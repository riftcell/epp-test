// Package rriadmin is the token-protected HTTP control listener of the stateful RRI simulator: reset or seed,
// state export, clock control, settle and runtime policy, plus an unauthenticated health probe.
package rriadmin

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/adminhttp"
	"github.com/riftcell/epp-test/internal/rrisim"
	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

// Controller is the control surface the admin API drives; *rrisim.Registry implements it.
type Controller interface {
	Reset() error
	ResetWithSeed(sd *seed.Seed) error
	Now() time.Time
	AdvanceBy(spec string) (time.Time, error)
	SetClock(t time.Time) (time.Time, error)
	Settle() error
	State() (*seed.Seed, error)
	Policy() rrisim.Policy
	SetPolicy(p rrisim.Policy) error
}

var _ Controller = (*rrisim.Registry)(nil)

// MetricsSource is an optional Controller extension: when the Controller implements it, GET /metrics serves
// its handler. Controllers without it answer 404 on that route.
type MetricsSource interface {
	MetricsHandler() http.Handler
}

// AuthInfo2Source is an optional Controller extension serving GET /domains/{name}/authinfo2.
// *rrisim.Registry implements it.
type AuthInfo2Source interface {
	AuthInfo2Of(domain string) (code string, expires time.Time, ok bool)
}

type handler struct {
	c    Controller
	hh   *adminhttp.Helper
	logf func(format string, args ...any)
}

// New returns the admin handler. /healthz is always open; every other route needs the bearer token when set.
func New(c Controller, o adminhttp.Options) http.Handler {
	hh := adminhttp.NewHelper(o)
	logf := o.Logf
	if logf == nil {
		logf = log.Printf
	}
	h := &handler{c: c, hh: hh, logf: logf}
	return adminhttp.Mux(hh, h.table())
}

// Routes lists the registered route patterns in table order.
func Routes() []string {
	return adminhttp.Patterns((&handler{}).table())
}

func (h *handler) table() []adminhttp.Route {
	return []adminhttp.Route{
		{Pattern: "GET /healthz", Open: true, Fn: h.healthz},
		{Pattern: "POST /reset", Fn: h.reset},
		{Pattern: "GET /state", Fn: h.state},
		{Pattern: "POST /clock/advance", Fn: h.advance},
		{Pattern: "POST /clock/set", Fn: h.setClock},
		{Pattern: "POST /settle", Fn: h.settle},
		{Pattern: "PUT /policy", Fn: h.putPolicy},
		{Pattern: "GET /metrics", Fn: h.metrics},
		{Pattern: "GET /domains/{name}/authinfo2", Fn: h.authInfo2},
	}
}

func (h *handler) writeErr(w http.ResponseWriter, err error) {
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &mbe):
		h.hh.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
	case errors.Is(err, rrisim.ErrNegativeDuration), strings.HasPrefix(err.Error(), "invalid offset"):
		h.hh.WriteJSON(w, http.StatusBadRequest, adminhttp.Msg(err))
	default:
		h.logf("rriadmin: internal error: %v", err)
		h.hh.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func (h *handler) metrics(w http.ResponseWriter, r *http.Request) {
	ms, ok := h.c.(MetricsSource)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ms.MetricsHandler().ServeHTTP(w, r)
}

func (h *handler) authInfo2(w http.ResponseWriter, r *http.Request) {
	src, ok := h.c.(AuthInfo2Source)
	if !ok {
		http.NotFound(w, r)
		return
	}
	code, exp, found := src.AuthInfo2Of(r.PathValue("name"))
	if !found {
		h.hh.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "no AuthInfo2 for domain"})
		return
	}
	h.hh.WriteJSON(w, http.StatusOK, map[string]string{"code": code, "expires": exp.UTC().Format(time.RFC3339)})
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) { h.hh.Healthz(w, r) }

func (h *handler) advance(w http.ResponseWriter, r *http.Request) {
	h.hh.Advance(h.c, h.writeErr)(w, r)
}

func (h *handler) setClock(w http.ResponseWriter, r *http.Request) {
	h.hh.SetClock(h.c, h.writeErr)(w, r)
}

func (h *handler) reset(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("registrar") != "" {
		h.hh.BadRequest(w, "per-registrar reset is not supported by the RRI mock: reset is global")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.hh.Maxbody()))
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		err = h.c.Reset()
	} else {
		sd, perr := seed.Parse("request body", body)
		if perr != nil {
			h.hh.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid seed", "details": adminhttp.Details(perr)})
			return
		}
		err = h.c.ResetWithSeed(sd)
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.hh.WriteJSON(w, http.StatusOK, map[string]string{"status": "reset", "now": h.c.Now().Format(time.RFC3339)})
}

func (h *handler) state(w http.ResponseWriter, _ *http.Request) {
	st, err := h.c.State()
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.hh.WriteJSON(w, http.StatusOK, st)
}

func (h *handler) settle(w http.ResponseWriter, _ *http.Request) {
	if err := h.c.Settle(); err != nil {
		h.writeErr(w, err)
		return
	}
	h.hh.WriteJSON(w, http.StatusOK, adminhttp.NowBody(h.c.Now()))
}

type policyBody struct {
	FailingNameservers []string `json:"failing_nameservers"`
	FailingDomains     []string `json:"failing_domains"`
}

func (h *handler) putPolicy(w http.ResponseWriter, r *http.Request) {
	var req policyBody
	if !h.hh.Decode(w, r, &req, h.writeErr) {
		return
	}
	if err := h.c.SetPolicy(rrisim.Policy{FailingNameservers: req.FailingNameservers, FailingDomains: req.FailingDomains}); err != nil {
		h.writeErr(w, err)
		return
	}
	p := h.c.Policy()
	h.hh.WriteJSON(w, http.StatusOK, policyBody{FailingNameservers: p.FailingNameservers, FailingDomains: p.FailingDomains})
}
