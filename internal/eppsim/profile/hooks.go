package profile

import (
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Env is the per-command context the eppsim core passes to hooks.
type Env struct {
	Now  time.Time // virtual clock
	ClID string    // logged-in registrar
	// Emit reports whether response extension XML in namespace uri may be sent: true unless strict services are on
	// and the session did not declare uri at login. nil means always true.
	Emit func(uri string) bool
}

// CanEmit reports whether extension XML in namespace uri may be sent.
func (e Env) CanEmit(uri string) bool { return e.Emit == nil || e.Emit(uri) }

// Hooks is a profile's Go behaviour (D-06). generic implements every method as a no-op, so the RFC baseline is
// unchanged.
type Hooks interface {
	// PreContactCreate may reject (non-nil) or augment in.
	PreContactCreate(p *Profile, env Env, frame []byte, in *store.ContactCreate) *result.Spec
	// PreContactUpdate may reject (non-nil) or augment in.
	PreContactUpdate(p *Profile, env Env, frame []byte, in *store.ContactUpdate) *result.Spec
	// ContactInfoExt returns extension XML for a contact info response; "" means no extension.
	ContactInfoExt(p *Profile, env Env, c store.Contact) string
	// DomainCheckExt returns extension XML for a domain check response, or a rejection.
	DomainCheckExt(p *Profile, env Env, frame []byte, results []store.CheckResult) (string, *result.Spec)
}

// baseHooks is the no-op implementation of every Hooks method.
type baseHooks struct{}

func (baseHooks) PreContactCreate(*Profile, Env, []byte, *store.ContactCreate) *result.Spec {
	return nil
}

func (baseHooks) PreContactUpdate(*Profile, Env, []byte, *store.ContactUpdate) *result.Spec {
	return nil
}

func (baseHooks) ContactInfoExt(*Profile, Env, store.Contact) string { return "" }

func (baseHooks) DomainCheckExt(*Profile, Env, []byte, []store.CheckResult) (string, *result.Spec) {
	return "", nil
}
