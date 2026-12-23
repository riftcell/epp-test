package epp

import (
	"log"

	"github.com/riftcell/epp-test/internal/eppxsd"
	"github.com/riftcell/epp-test/pkg/registrar"
)

var _ registrar.Validatable = (*GenericEPPAdapter)(nil)

// validationState is the adapter's validation configuration. A nil pointer on
// the adapter means validation is off and the send path does no extra work.
type validationState struct {
	requests, responses registrar.ValidateMode
	onWarn              func(*registrar.SchemaError)
}

// normalizeValidation maps an enabled Validation to concrete modes: an empty
// direction means warn, "off" disables it.
func normalizeValidation(v registrar.Validation) (req, resp registrar.ValidateMode) {
	n := func(m registrar.ValidateMode) registrar.ValidateMode {
		if m == "" {
			return registrar.ValidateWarn
		}
		return m
	}
	return n(v.Requests), n(v.Responses)
}

func newValidationState(v registrar.Validation, onWarn func(*registrar.SchemaError)) *validationState {
	req, resp := normalizeValidation(v)
	if onWarn == nil {
		onWarn = defaultSchemaWarn
	}
	return &validationState{requests: req, responses: resp, onWarn: onWarn}
}

func defaultSchemaWarn(e *registrar.SchemaError) {
	log.Printf("epp client: schema warning: %s", e.Error())
}

// WithValidation enables XSD validation. The zero Validation means warn in
// both directions; reject is opt-in per direction.
func WithValidation(v registrar.Validation) Option {
	return func(a *GenericEPPAdapter) {
		a.validation = newValidationState(v, a.onSchemaWarn)
	}
}

// WithOnSchemaWarning sets the callback receiving warn-mode violations. The
// default logs via the standard logger.
func WithOnSchemaWarning(fn func(*registrar.SchemaError)) Option {
	return func(a *GenericEPPAdapter) {
		a.onSchemaWarn = fn
		if a.validation != nil {
			a.validation.onWarn = fn
		}
	}
}

// SetValidation implements registrar.Validatable. It is safe to call between
// steps; the returned function restores the previous state.
func (a *GenericEPPAdapter) SetValidation(v registrar.Validation, onWarn func(*registrar.SchemaError)) func() {
	a.valMu.Lock()
	prev := a.validation
	a.validation = newValidationState(v, onWarn)
	a.valMu.Unlock()
	return func() {
		a.valMu.Lock()
		a.validation = prev
		a.valMu.Unlock()
	}
}

func (a *GenericEPPAdapter) currentValidation() *validationState {
	a.valMu.RLock()
	defer a.valMu.RUnlock()
	return a.validation
}

// check validates frame in the given direction under the configured mode. It
// returns a non-nil error only in reject mode.
func (a *GenericEPPAdapter) check(frame []byte, dir eppxsd.Direction) *registrar.SchemaError {
	st := a.currentValidation()
	if st == nil {
		return nil
	}
	mode := st.requests
	if dir == eppxsd.DirResponse {
		mode = st.responses
	}
	if mode == registrar.ValidateOff || mode == "" {
		return nil
	}
	b, err := eppxsd.Bundle()
	if err != nil {
		return nil //nolint:nilerr // fail open: an unavailable schema bundle disables the check rather than failing the command
	}
	res := b.Validate(frame, dir)
	if res.OK() {
		return nil
	}
	is := res.Issues[0]
	se := &registrar.SchemaError{Direction: string(dir), Namespace: is.Namespace, Element: is.Element, Reason: is.Reason}
	if mode == registrar.ValidateReject {
		return se
	}
	st.onWarn(se)
	return nil
}

// validateOutgoing returns a *SchemaError only in reject mode.
func (a *GenericEPPAdapter) validateOutgoing(payload []byte) *registrar.SchemaError {
	return a.check(payload, eppxsd.DirRequest)
}

// validateIncoming returns a *SchemaError only in reject mode.
func (a *GenericEPPAdapter) validateIncoming(resp []byte) *registrar.SchemaError {
	return a.check(resp, eppxsd.DirResponse)
}
