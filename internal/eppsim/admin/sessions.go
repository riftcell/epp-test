package admin

import (
	"net/http"
)

// settle forces pending eager settlement and reports the virtual clock.
func (h *handler) settle(w http.ResponseWriter, _ *http.Request) {
	if err := h.c.Settle(); err != nil {
		h.writeErr(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, nowBody(h.c.Now()))
}

// sessions reports per-registrar session records and the active count.
func (h *handler) sessions(w http.ResponseWriter, _ *http.Request) {
	h.writeJSON(w, http.StatusOK, h.c.Sessions())
}

// setPassword sets a strict-auth password at runtime. The password is never logged or echoed.
func (h *handler) setPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !h.decode(w, r, &req) {
		return
	}
	if req.Password == "" {
		h.badRequest(w, "password must not be empty")
		return
	}
	if err := h.c.SetPassword(r.PathValue("clID"), req.Password); err != nil {
		h.writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
