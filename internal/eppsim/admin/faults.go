package admin

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/fault"
)

func wantsYAML(r *http.Request) bool {
	a := r.Header.Get("Accept")
	return strings.Contains(a, "application/yaml") || strings.Contains(a, "text/yaml")
}

func (h *handler) writeProfile(w http.ResponseWriter, r *http.Request) {
	p := h.c.FaultProfile()
	if wantsYAML(r) {
		out, err := yaml.Marshal(p)
		if err != nil {
			h.writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(out); err != nil {
			h.logf("admin: write faults: %v", err)
		}
		return
	}
	h.writeJSON(w, http.StatusOK, p)
}

func (h *handler) getFaults(w http.ResponseWriter, r *http.Request) { h.writeProfile(w, r) }

func (h *handler) putFaults(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBody))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			h.writeErr(w, err)
		} else {
			h.badRequest(w, "read body: "+err.Error())
		}
		return
	}
	var p fault.FaultProfile
	ct := r.Header.Get("Content-Type")
	mt := ""
	if ct != "" {
		var perr error
		mt, _, perr = mime.ParseMediaType(ct)
		if perr != nil {
			h.writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "invalid Content-Type"})
			return
		}
	}
	switch mt {
	case "application/json":
		p, err = fault.ParseProfileJSON(body)
	case "", "application/yaml", "text/yaml", "application/x-yaml":
		p, err = fault.ParseProfile(body)
	default:
		h.writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "unsupported Content-Type " + mt + ": use application/yaml or application/json"})
		return
	}
	if err != nil {
		h.badRequest(w, err.Error())
		return
	}
	if err := h.c.SetFaultProfile(p); err != nil {
		h.badRequest(w, err.Error())
		return
	}
	h.writeProfile(w, r)
}

func (h *handler) deleteFaults(w http.ResponseWriter, r *http.Request) {
	h.c.ClearFaultProfile()
	h.writeProfile(w, r)
}

func (h *handler) caPEM(w http.ResponseWriter, _ *http.Request) {
	if len(h.ca) == 0 {
		h.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no generated CA: the server uses a fixed certificate"})
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(h.ca); err != nil {
		h.logf("admin: write ca.pem: %v", err)
	}
}
