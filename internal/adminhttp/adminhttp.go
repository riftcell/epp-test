// Package adminhttp is the leaf HTTP layer shared by the simulators' admin APIs: bearer auth, JSON helpers, a route
// table that maps to a mux, generic clock handlers and the listener lifecycle. It imports only the standard library
// and simtime so the RRI binary can use it without linking the EPP simulator.
package adminhttp

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
)

const defaultMaxBody int64 = 1 << 20

// Options configures a Helper. Token "" disables auth (allowed only on loopback, see ValidateBind).
type Options struct {
	Token   string
	MaxBody int64 // default 1 << 20
	Logf    func(format string, args ...any)
}

// Helper carries the token, body limit and log sink shared by handlers.
type Helper struct {
	token   string
	maxBody int64
	logf    func(format string, args ...any)
}

// NewHelper applies defaults (MaxBody 1 MiB, Logf log.Printf).
func NewHelper(o Options) *Helper {
	h := &Helper{token: o.Token, maxBody: o.MaxBody, logf: o.Logf}
	if h.logf == nil {
		h.logf = log.Printf
	}
	if h.maxBody <= 0 {
		h.maxBody = defaultMaxBody
	}
	return h
}

// Maxbody returns the request body limit.
func (h *Helper) Maxbody() int64 { return h.maxBody }

// Auth enforces "Authorization: Bearer <token>" with a constant-time compare of fixed-length digests.
func (h *Helper) Auth(next http.HandlerFunc) http.Handler {
	if h.token == "" {
		return next
	}
	want := sha256.Sum256([]byte(h.token))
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
			h.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	})
}

// WriteJSON writes v as indented JSON with the given status.
func (h *Helper) WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		h.logf("admin: write response: %v", err)
	}
}

// BadRequest writes a 400 {"error": text}.
func (h *Helper) BadRequest(w http.ResponseWriter, text string) {
	h.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": text})
}

// Decode reads a size-limited JSON body with unknown fields rejected. A body-too-large error goes to onErr; any
// other failure answers 400.
func (h *Helper) Decode(w http.ResponseWriter, r *http.Request, v any, onErr func(http.ResponseWriter, error)) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, h.maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			onErr(w, err)
		} else {
			h.BadRequest(w, "invalid JSON body: "+err.Error())
		}
		return false
	}
	return true
}

// Msg is the {"error": ...} body of err.
func Msg(err error) map[string]string { return map[string]string{"error": err.Error()} }

// Details flattens an errors.Join into one string per error.
func Details(err error) []string {
	if j, ok := err.(interface{ Unwrap() []error }); ok { //nolint:errorlint // joined errors are not wrapped chains
		var out []string
		for _, e := range j.Unwrap() {
			out = append(out, e.Error())
		}
		return out
	}
	return []string{err.Error()}
}

// Route is one admin endpoint; open routes skip the bearer token.
type Route struct {
	Pattern string
	Open    bool
	Fn      http.HandlerFunc
}

// Mux registers routes: open ones plain, the rest behind Auth.
func Mux(h *Helper, routes []Route) http.Handler {
	mux := http.NewServeMux()
	for _, rt := range routes {
		if rt.Open {
			mux.HandleFunc(rt.Pattern, rt.Fn)
		} else {
			mux.Handle(rt.Pattern, h.Auth(rt.Fn))
		}
	}
	return mux
}

// Patterns lists the route patterns in table order.
func Patterns(routes []Route) []string {
	out := make([]string, len(routes))
	for i, rt := range routes {
		out[i] = rt.Pattern
	}
	return out
}
