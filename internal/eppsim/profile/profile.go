package profile

import (
	"embed"
	"errors"
	"fmt"
	"log"
	"maps"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Provenance is the evidence statement attached to every named profile.
const Provenance = "documentation-based, not OT&E-verified"

// ErrUnknown is wrapped by Get for a profile name that does not exist.
var ErrUnknown = errors.New("unknown profile")

//go:embed data
var dataFS embed.FS

var builders = map[string]func() Hooks{
	"generic":   func() Hooks { return genericHooks{} },
	"nicat":     func() Hooks { return nicatHooks{} },
	"internetx": func() Hooks { return internetxHooks{} },
	"eurid":     func() Hooks { return euridHooks{} },
}

// Profile is one registry profile instance. Each Get returns a fresh value: guess-rule log state is per server.
type Profile struct {
	name      string
	data      Data
	ledger    Ledger
	byID      map[string]Rule
	hooks     Hooks
	user      bool                             // loaded from a user profile file
	source    string                           // "file" for user profiles
	base      string                           // base built-in profile of a user profile
	lifecycle *LifecycleDefaults               // user-file lifecycle defaults; nil for built-ins
	templates map[string]string                // user-file poll message templates
	fired     sync.Map                         // rule id -> struct{}; guess rules already logged (D-03)
	logf      func(format string, args ...any) // log.Printf; tests replace it
}

// LifecycleDefaults are the lifecycle defaults set by a user profile file; nil pointers mean unset.
type LifecycleDefaults struct {
	Grace           *bool
	AddGrace        *time.Duration
	RenewGrace      *time.Duration
	AutoRenewGrace  *time.Duration
	TransferGrace   *time.Duration
	ExDateMode      *string
	TransferLock    *time.Duration
	ContactTransfer *bool
	HostAttr        *bool
	RestoreMode     *string
	PollFormat      *string
	RGP             *bool
	DeleteGrace     *time.Duration
	Quarantine      *time.Duration

	// Set only by built-in lifecycle sets; user files do not use these.
	TransferWindow    *time.Duration
	AuthInfoTTL       *time.Duration
	AuthInfoTTLReason string
}

// Defaults are the behaviour defaults of a profile.
type Defaults struct {
	Lifecycle     *LifecycleDefaults // user profiles only
	PollTemplates map[string]string  // built-in wording (eurid) merged under user-file wording

	TransferImmediate bool          // complete authInfo transfer requests at once (nicat, D-14)
	AuthInfoTTL       time.Duration // domain authInfo validity on the virtual clock; 0 = never expires (eurid, D-18)
	AuthInfoTTLReason string        // extValue reason for an expired authInfo, rule-id prefixed
}

// Info is the profile summary reported by the control surface.
type Info struct {
	Name       string `json:"profile"`
	Provenance string `json:"provenance"`
	GuessRules int    `json:"guess_rules"`
	Rules      int    `json:"rules"`

	Source        string   `json:"source,omitempty"`
	Base          string   `json:"base,omitempty"`
	PollTemplates []string `json:"poll_templates,omitempty"`
}

// Names lists the valid profile names.
func Names() []string { return []string{"generic", "nicat", "internetx", "eurid"} }

// Get returns a fresh profile; "" selects generic.
func Get(name string) (*Profile, error) {
	if name == "" {
		name = "generic"
	}
	mk, ok := builders[name]
	if !ok {
		return nil, fmt.Errorf("%w %q (want generic, nicat, internetx or eurid)", ErrUnknown, name)
	}
	if name == "generic" {
		return newProfile("generic", Data{Name: "generic"}, Ledger{}, mk()), nil
	}
	pb, lb, err := readData(name)
	if err != nil {
		return nil, err
	}
	return load(name, pb, lb, mk())
}

// LedgerFor returns the parsed and validated embedded ledger of a named profile.
func LedgerFor(name string) (Ledger, error) {
	if _, ok := builders[name]; !ok || name == "generic" {
		return Ledger{}, fmt.Errorf("%w %q (want nicat, internetx or eurid)", ErrUnknown, name)
	}
	_, lb, err := readData(name)
	if err != nil {
		return Ledger{}, err
	}
	l, err := ParseLedger(lb)
	if err != nil {
		return Ledger{}, fmt.Errorf("profile %s: %w", name, err)
	}
	if err := ValidateLedger(name, l); err != nil {
		return Ledger{}, err
	}
	return l, nil
}

func readData(name string) (profileYAML, ledgerYAML []byte, err error) {
	profileYAML, err = dataFS.ReadFile("data/" + name + "/profile.yaml")
	if err != nil {
		return nil, nil, fmt.Errorf("profile %s: %w", name, err)
	}
	ledgerYAML, err = dataFS.ReadFile("data/" + name + "/ledger.yaml")
	if err != nil {
		return nil, nil, fmt.Errorf("profile %s: %w", name, err)
	}
	return profileYAML, ledgerYAML, nil
}

// load builds a profile from raw bytes so tests can feed bad input.
func load(name string, profileYAML, ledgerYAML []byte, h Hooks) (*Profile, error) {
	l, err := ParseLedger(ledgerYAML)
	if err != nil {
		return nil, fmt.Errorf("profile %s: %w", name, err)
	}
	if err := ValidateLedger(name, l); err != nil {
		return nil, err
	}
	d, err := parseData(name, profileYAML)
	if err != nil {
		return nil, err
	}
	p := newProfile(name, d, l, h)
	for _, id := range d.RuleRefs() {
		if _, ok := p.byID[id]; !ok {
			return nil, fmt.Errorf("profile %s: profile.yaml cites rule %s that is not in ledger.yaml", name, id)
		}
	}
	return p, nil
}

func newProfile(name string, d Data, l Ledger, h Hooks) *Profile {
	p := &Profile{name: name, data: d, ledger: l, byID: map[string]Rule{}, hooks: h, logf: log.Printf}
	for _, r := range l.Rules {
		p.byID[r.ID] = r
	}
	return p
}

// WithLogf returns a copy of p that logs through f (nil keeps the global log.Printf). The copy gets its own
// guess-rule dedup state, so a Profile shared between Servers is never mutated.
func (p *Profile) WithLogf(f func(format string, args ...any)) *Profile {
	if f == nil {
		f = log.Printf
	}
	return &Profile{name: p.name, data: p.data, ledger: p.ledger, byID: p.byID, hooks: p.hooks, user: p.user,
		source: p.source, base: p.base, lifecycle: p.lifecycle, templates: p.templates, logf: f}
}

// Name returns the profile name.
func (p *Profile) Name() string { return p.name }

// Generic reports whether this is the RFC baseline profile.
func (p *Profile) Generic() bool { return p.name == "generic" }

// Label is the svID label of the greeting; "" for generic.
func (p *Profile) Label() string {
	if p.user {
		return "epp-mock " + p.name + ": user-defined profile (file)"
	}
	if p.Generic() {
		return ""
	}
	return "epp-mock " + p.name + ": " + Provenance
}

// UserDefined reports whether the profile was loaded from a user profile file.
func (p *Profile) UserDefined() bool { return p.user }

// Base returns the base built-in profile name (the profile's own name for built-ins).
func (p *Profile) Base() string {
	if p.base != "" {
		return p.base
	}
	return p.name
}

// Source returns "file" for user profiles and "" for built-ins.
func (p *Profile) Source() string { return p.source }

// PollTemplates returns a copy of the poll message templates; nil when none.
func (p *Profile) PollTemplates() map[string]string {
	if len(p.templates) == 0 && len(p.data.PollMessages) == 0 {
		return nil
	}
	out := make(map[string]string, len(p.data.PollMessages)+len(p.templates))
	for k, m := range p.data.PollMessages {
		out[k] = m.Value
	}
	maps.Copy(out, p.templates) // user-file wording wins over built-in wording
	return out
}

// TemplatedClasses lists the poll template classes that have a template, sorted.
func (p *Profile) TemplatedClasses() []string {
	pt := p.PollTemplates()
	out := make([]string, 0, len(pt))
	for k := range pt {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ExtURIs lists the extension namespaces advertised in the greeting; nil for generic.
func (p *Profile) ExtURIs() []string {
	if len(p.data.ExtURIs) == 0 {
		return nil
	}
	out := make([]string, len(p.data.ExtURIs))
	for i, e := range p.data.ExtURIs {
		out[i] = e.URI
	}
	return out
}

// ExtAliases returns alias -> canonical namespace URIs; empty when the profile has none.
func (p *Profile) ExtAliases() map[string]string {
	out := make(map[string]string, len(p.data.ExtAliases))
	for _, e := range p.data.ExtAliases {
		out[e.Alias] = e.Canonical
	}
	return out
}

// CanonicalExt maps an alias to its canonical URI; any other input is returned unchanged.
func (p *Profile) CanonicalExt(uri string) string {
	for _, e := range p.data.ExtAliases {
		if e.Alias == uri {
			return e.Canonical
		}
	}
	return uri
}

// ExtNamespaces returns canonical followed by every alias mapping to it, in data order.
func (p *Profile) ExtNamespaces(canonical string) []string {
	out := []string{canonical}
	for _, e := range p.data.ExtAliases {
		if e.Canonical == canonical {
			out = append(out, e.Alias)
		}
	}
	return out
}

// Data returns the parsed profile data.
func (p *Profile) Data() Data { return p.data }

// Ledger returns the evidence ledger.
func (p *Profile) Ledger() Ledger { return p.ledger }

// GuessRules counts ledger rules with confidence guess.
func (p *Profile) GuessRules() int {
	n := 0
	for _, r := range p.ledger.Rules {
		if r.Confidence == Guess {
			n++
		}
	}
	return n
}

// SupportsScheduledDelete reports whether the profile handles domain-ext:delete schedule and cancel (eurid).
func (p *Profile) SupportsScheduledDelete() bool { return p.data.ScheduledDelete }

// ScheduledDeleteLocks reports whether a scheduled delete locks the domain (nic.at style).
func (p *Profile) ScheduledDeleteLocks() bool {
	return p.data.ScheduledDelete && p.data.ScheduledDeleteLocks != nil && p.data.ScheduledDeleteLocks.Value
}

// WithdrawRegistrar returns the pseudo-registrar clID withdrawn domains move to; "" when the profile has none.
func (p *Profile) WithdrawRegistrar() string {
	if p.data.Withdraw == nil {
		return ""
	}
	return p.data.Withdraw.Registrar
}

// CaseDefaults returns the default verification case deadlines; the zero value when the profile has none.
func (p *Profile) CaseDefaults() store.CaseDefaults {
	v := p.data.Verification
	if v == nil {
		return store.CaseDefaults{}
	}
	d, _ := time.ParseDuration(v.Deactivate)      //nolint:errcheck // validated by parseData
	h, _ := time.ParseDuration(v.DeleteAfterHold) //nolint:errcheck // validated by parseData
	return store.CaseDefaults{Deactivate: d, DeleteAfterHold: h}
}

// CasePayload renders the profile payload of a verification case poll message; ok is false when the profile
// has no own format.
func (p *Profile) CasePayload(ev store.PollEventData) (store.PollPayload, bool) {
	return p.hooks.CasePayload(p, ev)
}

// PollFormatter returns the profile's poll message formatter, or nil when the profile has no own poll format.
func (p *Profile) PollFormatter() func(store.PollEventData) (store.PollPayload, bool) {
	if p.data.PollFormat == nil {
		return nil
	}
	return func(ev store.PollEventData) (store.PollPayload, bool) { return p.hooks.PollFormat(p, ev) }
}

// AllowEmptyContactAuthInfo reports whether contacts may have no authInfo (nic.at).
func (p *Profile) AllowEmptyContactAuthInfo() bool {
	c := p.data.Contact
	return c != nil && c.AllowEmptyAuthInfo != nil && c.AllowEmptyAuthInfo.Value
}

// Defaults returns the behaviour defaults from the profile data.
func (p *Profile) Defaults() Defaults {
	var d Defaults
	if t := p.data.Defaults.TransferImmediate; t != nil {
		d.TransferImmediate = t.Value
	}
	if t := p.data.Defaults.AuthInfoTTL; t != nil {
		if dur, err := time.ParseDuration(t.Value); err == nil && dur > 0 {
			d.AuthInfoTTL = dur
			id := ""
			if len(t.Rules) > 0 {
				id = t.Rules[0]
			}
			if p.user {
				d.AuthInfoTTLReason = fmt.Sprintf("authInfo expired: valid for %d days after it was set", int(dur/(24*time.Hour)))
			} else {
				d.AuthInfoTTLReason = fmt.Sprintf("[%s] authInfo expired: valid for %d days after it was set", id, int(dur/(24*time.Hour)))
			}
		}
	}
	if p.user {
		d.Lifecycle = p.lifecycle
	}
	d.PollTemplates = p.PollTemplates()
	return d
}

// Info summarises the profile.
func (p *Profile) Info() Info {
	if p.user {
		return Info{Name: p.name, Provenance: "user-defined, not verified", Source: p.source, Base: p.base, PollTemplates: p.TemplatedClasses()}
	}
	if p.Generic() {
		return Info{Name: "generic", Provenance: "RFC baseline (no registry profile)"}
	}
	return Info{Name: p.name, Provenance: Provenance, GuessRules: p.GuessRules(), Rules: len(p.ledger.Rules)}
}

// Fire records that rule id applied; a guess rule is logged once per Profile (D-03).
func (p *Profile) Fire(id string) {
	r, ok := p.byID[id]
	if !ok {
		p.logf("profile=%s: unknown rule id %s", p.name, id)
		return
	}
	if r.Confidence != Guess {
		return
	}
	if _, loaded := p.fired.LoadOrStore(id, struct{}{}); loaded {
		return
	}
	p.logf("profile=%s: guess rule %s fired (%s)", p.name, id, r.Description)
}

// Reject builds a rejection Spec citing rule id; reason is prefixed with the id and capped to result.MaxDetailLen.
func (p *Profile) Reject(code result.Code, id, value, reason string) *result.Spec {
	p.Fire(id)
	r := "[" + id + "] " + reason
	if len(r) > result.MaxDetailLen {
		n := result.MaxDetailLen
		for n > 0 && !utf8.RuneStart(r[n]) {
			n--
		}
		r = r[:n]
	}
	return &result.Spec{Code: code, Value: value, Reason: r}
}

// PreContactCreate delegates to the profile hooks.
func (p *Profile) PreContactCreate(env Env, frame []byte, in *store.ContactCreate) *result.Spec {
	return p.hooks.PreContactCreate(p, env, frame, in)
}

// PreContactUpdate delegates to the profile hooks.
func (p *Profile) PreContactUpdate(env Env, frame []byte, in *store.ContactUpdate) *result.Spec {
	return p.hooks.PreContactUpdate(p, env, frame, in)
}

// PreDomainDelete delegates to the profile hooks.
func (p *Profile) PreDomainDelete(env Env, frame []byte) (store.DeleteOptions, *result.Spec) {
	return p.hooks.PreDomainDelete(p, env, frame)
}

// PreDomainTransfer delegates to the profile hooks.
func (p *Profile) PreDomainTransfer(env Env, op string, frame []byte) (PreTransfer, *result.Spec) {
	return p.hooks.PreDomainTransfer(p, env, op, frame)
}

// ProfileCommand delegates to the profile hooks: it reports whether the frame is a profile-specific command.
func (p *Profile) ProfileCommand(env Env, frame []byte) (ProfileCmd, bool) {
	return p.hooks.ProfileCommand(p, env, frame)
}

// DomainInfoExt delegates to the profile hooks.
func (p *Profile) DomainInfoExt(env Env, v store.DomainView) string {
	return p.hooks.DomainInfoExt(p, env, v)
}

// ContactInfoExt delegates to the profile hooks.
func (p *Profile) ContactInfoExt(env Env, c store.Contact) string {
	return p.hooks.ContactInfoExt(p, env, c)
}

// DomainCheckExt delegates to the profile hooks.
func (p *Profile) DomainCheckExt(env Env, frame []byte, results []store.CheckResult) (string, *result.Spec) {
	return p.hooks.DomainCheckExt(p, env, frame, results)
}
