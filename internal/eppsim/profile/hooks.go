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
	// ExtForm returns the URI the session declared for the canonical extension URI (an alias or the canonical
	// itself), or "" when undeclared. nil means no alias awareness.
	ExtForm func(canonical string) string
}

// CanEmit reports whether extension XML in namespace uri may be sent.
func (e Env) CanEmit(uri string) bool { return e.Emit == nil || e.Emit(uri) }

// ProfileCmd is a profile-specific command whose frame the core parser does not classify (it has no command
// element under epp). Reject, when set, answers the command after the login check; otherwise Run executes it
// and a nil error answers 1000. Store errors map through the server's usual error mapper.
type ProfileCmd struct {
	Name   string // metrics and log label
	ClTRID string
	NS     string // extension namespace the command needs declared under strict services; "" = none
	Reject *result.Spec
	Run    func(reg *store.Registry, clID string) error
}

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
	// PreDomainDelete parses profile delete extensions: it returns the store delete options or a rejection.
	PreDomainDelete(p *Profile, env Env, frame []byte) (store.DeleteOptions, *result.Spec)
	// PreDomainTransfer parses profile transfer extensions for op (request or reject): it returns the payload for the
	// store or a rejection. The default is a zero PreTransfer.
	PreDomainTransfer(p *Profile, env Env, op string, frame []byte) (PreTransfer, *result.Spec)
	// DomainInfoExt returns extension XML for a domain info response; "" means none.
	DomainInfoExt(p *Profile, env Env, v store.DomainView) string
	// CasePayload renders the payload of a verification case poll message (class verification_*); ok=false keeps
	// the generic message.
	CasePayload(p *Profile, ev store.PollEventData) (store.PollPayload, bool)
	// PollFormat renders the profile's own payload of a server-initiated poll message when the poll format is
	// profile; ok=false keeps the generic message.
	PollFormat(p *Profile, ev store.PollEventData) (store.PollPayload, bool)
	// ProfileCommand recognises a profile-specific command frame that has no command element (nic.at withdraw).
	// handled=false leaves the frame to the normal "no command element" answer.
	ProfileCommand(p *Profile, env Env, frame []byte) (cmd ProfileCmd, handled bool)
}

// PreTransfer is what PreDomainTransfer hands to the transfer handler: the vendor payload of a request and the
// vendor reject reason (0 = none).
type PreTransfer struct {
	Ext        *store.TransferExt
	NackReason int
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

func (baseHooks) PreDomainDelete(*Profile, Env, []byte) (store.DeleteOptions, *result.Spec) {
	return store.DeleteOptions{}, nil
}

func (baseHooks) PreDomainTransfer(*Profile, Env, string, []byte) (PreTransfer, *result.Spec) {
	return PreTransfer{}, nil
}

func (baseHooks) DomainInfoExt(*Profile, Env, store.DomainView) string { return "" }

func (baseHooks) ProfileCommand(*Profile, Env, []byte) (ProfileCmd, bool) { return ProfileCmd{}, false }

func (baseHooks) CasePayload(*Profile, store.PollEventData) (store.PollPayload, bool) {
	return store.PollPayload{}, false
}

func (baseHooks) PollFormat(*Profile, store.PollEventData) (store.PollPayload, bool) {
	return store.PollPayload{}, false
}
