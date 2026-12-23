package eppsim

import (
	"errors"
	"slices"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Sentinel errors returned by the control API.
var (
	ErrStateless              = errors.New("stateful mode is required: the server runs with --mode stateless")
	ErrConnectionScope        = errors.New("not available under --state-scope connection: registries are per-connection and ephemeral")
	ErrNeedRegistrar          = errors.New("registrar is required under --state-scope registrar")
	ErrRegistrarScopeRequired = errors.New("per-registrar reset needs --state-scope registrar")
	ErrStrictAuthOff          = errors.New("strict auth is off")
	ErrEmptyPassword          = errors.New("password must not be empty")
	ErrEmptyLoginID           = errors.New("login id must not be empty")
	ErrNegativeDuration       = errors.New("clock can only advance forward; use SetClock to move it back")

	// ErrFixtureEffectStateless is returned by NewServer when a fixture uses effect: core in stateless mode.
	ErrFixtureEffectStateless = errors.New("fixtures with effect: core need stateful mode: the server runs with --mode stateless")

	// ErrReplayStrictNoReplay is returned by NewServer when ReplayStrict is set without a Replay source.
	ErrReplayStrictNoReplay = errors.New("eppsim: ReplayStrict requires a replay source")
)

// SeedError wraps every seed validation problem (errors.Join inside). Callers map it to HTTP 400.
type SeedError struct{ Err error }

func (e *SeedError) Error() string { return "invalid seed: " + e.Err.Error() }
func (e *SeedError) Unwrap() error { return e.Err }

func (s *Server) stateless() bool { return s.cfg.Mode == ModeStateless }

// Reset restores the startup state (D-08..D-10). Lock order: resetMu -> cmdMu(W) -> s.mu -> regMu -> Registry.mu.
// Open connections are closed without latching shutdown, so clients can reconnect immediately.
func (s *Server) Reset() error {
	if s.stateless() {
		return ErrStateless
	}
	s.resetMu.Lock()
	defer s.resetMu.Unlock()
	return s.resetLocked()
}

// ResetRegistrar drops one registrar's registry and closes only that registrar's sessions (D-03).
// The next login builds a fresh registry from the shared baseline. A registrar that never logged in is a no-op (D-05).
// Fixture counters for that login restart; svTRID, the clock, the baseline and the fault profile are untouched.
func (s *Server) ResetRegistrar(clID string) error {
	if s.stateless() {
		return ErrStateless
	}
	if s.cfg.StateScope != ScopeRegistrar {
		return ErrRegistrarScopeRequired
	}
	if clID == "" {
		return ErrNeedRegistrar
	}
	s.resetMu.Lock()
	defer s.resetMu.Unlock()
	s.cmdMu.Lock() // waits for in-flight commands; blocks new ones
	defer s.cmdMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeConnsForLocked(clID)
	s.regMu.Lock()
	delete(s.byClID, clID)
	s.regMu.Unlock()
	s.fxCounts.ResetKey(clID)
	s.auth.resetOne(clID)
	return nil
}

// SetPassword adds or changes the strict-auth password for clID at runtime (D-16). It applies at the next
// login; open sessions stay. A full Reset or ResetRegistrar restores the configured value (an added login disappears).
func (s *Server) SetPassword(clID, pw string) error {
	if s.stateless() || !s.auth.isStrict() {
		return ErrStrictAuthOff
	}
	if clID == "" {
		return ErrEmptyLoginID
	}
	if pw == "" {
		return ErrEmptyPassword
	}
	s.auth.set(clID, pw)
	return nil
}

// ResetWithSeed validates sd against the clock start (all errors, *SeedError) and only then makes it the new
// baseline and resets (D-15). On error nothing changes. sd == nil means "empty world".
func (s *Server) ResetWithSeed(sd *seed.Seed) error {
	if s.stateless() {
		return ErrStateless
	}
	s.resetMu.Lock()
	defer s.resetMu.Unlock()
	var snap store.Snapshot
	if sd != nil {
		var err error
		snap, err = sd.Check(s.clockStart, s.registryOptions("global"))
		if err != nil {
			return &SeedError{Err: err}
		}
	}
	s.baseMu.Lock()
	s.baseline = sd
	s.baseSnap = snap
	s.baseMu.Unlock()
	return s.resetLocked()
}

// resetLocked does the reset; the caller holds resetMu.
func (s *Server) resetLocked() error {
	s.cmdMu.Lock() // waits for in-flight commands; blocks new ones
	defer s.cmdMu.Unlock()
	s.mu.Lock() // no conn can be tracked mid-reset
	defer s.mu.Unlock()
	s.gen.Add(1)         // sessions from before the reset are now stale
	s.closeConnsLocked() // D-09; does NOT set closing (Pitfall 2)
	s.svTRID.Store(0)    // D-10: next response is mock-1
	s.fxCounts.Reset()   // D-17: fixture occurrence and sequence counters restart
	s.connSeq.Store(0)
	s.auth.reset() // Phase 8 D-14
	s.clock.Set(s.clockStart)
	s.regMu.Lock()
	s.byClID = map[string]*store.Registry{}
	s.regMu.Unlock()
	s.baseMu.Lock()
	snap := s.baseSnap
	s.baseMu.Unlock()
	return s.global.Reset(s.registryOptions("global"), snap) //nolint:wrapcheck // typed store error passed through
}

// settleAll applies due lifecycle events on the global, every per-registrar and every live per-connection
// registry after a clock move. Registry.Settle is a no-op unless a lifecycle option is active, so default
// behaviour is unchanged.
func (s *Server) settleAll() {
	s.global.Settle()
	s.regMu.Lock()
	regs := make([]*store.Registry, 0, len(s.byClID))
	for _, r := range s.byClID {
		regs = append(regs, r)
	}
	s.regMu.Unlock()
	if s.cfg.StateScope == ScopeConnection {
		// In other scopes rec.reg aliases a shared registry that is settled above.
		s.mu.Lock()
		for _, rec := range s.conns {
			if rec.reg != nil && !rec.ended {
				regs = append(regs, rec.reg)
			}
		}
		s.mu.Unlock()
	}
	for _, r := range regs {
		r.Settle()
	}
}

// Settle applies every due clock event on every registry now. It is a no-op when nothing is due.
// It returns ErrStateless in stateless mode. It is needed with the running clock, where nothing moves the
// clock eagerly.
func (s *Server) Settle() error {
	if s.stateless() {
		return ErrStateless
	}
	s.settleAll()
	return nil
}

// Now returns the current virtual time.
func (s *Server) Now() time.Time { return s.clock.Now() }

// Advance moves the virtual clock forward by d (D-11); d < 0 returns ErrNegativeDuration.
func (s *Server) Advance(d time.Duration) (time.Time, error) {
	if s.stateless() {
		return time.Time{}, ErrStateless
	}
	if d < 0 {
		return time.Time{}, ErrNegativeDuration
	}
	s.clock.Advance(d)
	s.settleAll()
	return s.clock.Now(), nil
}

// AdvanceBy parses spec with seed.ParseOffset and advances to Offset.Apply(now).
func (s *Server) AdvanceBy(spec string) (time.Time, error) {
	if s.stateless() {
		return time.Time{}, ErrStateless
	}
	off, err := seed.ParseOffset(spec)
	if err != nil {
		return time.Time{}, err //nolint:wrapcheck // parse error is already descriptive
	}
	now := s.clock.Now()
	target := off.Apply(now)
	if target.Before(now) {
		return time.Time{}, ErrNegativeDuration
	}
	s.clock.Advance(target.Sub(now))
	s.settleAll()
	return s.clock.Now(), nil
}

// SetClock sets the virtual clock to t (UTC, truncated to seconds). Moving backwards is ALLOWED: registry
// bookkeeping is recomputed from data, and effects already applied are not undone; use Reset for that.
func (s *Server) SetClock(t time.Time) (time.Time, error) {
	if s.stateless() {
		return time.Time{}, ErrStateless
	}
	s.clock.Set(t)
	s.settleAll()
	return s.clock.Now(), nil
}

// EnqueuedMessage is the result of Enqueue.
type EnqueuedMessage struct {
	Registrar, ID string
	QDate         time.Time
	Text          string
}

// targetRegistry resolves the registry a control call addresses. Under ScopeRegistrar the registry is created
// lazily, exactly as a login by that registrar would create it.
func (s *Server) targetRegistry(registrar string) (*store.Registry, error) {
	if s.stateless() {
		return nil, ErrStateless
	}
	switch s.cfg.StateScope {
	case ScopeRegistrar:
		if registrar == "" {
			return nil, ErrNeedRegistrar
		}
		return s.registryFor(registrar), nil
	case ScopeConnection:
		return nil, ErrConnectionScope
	default:
		return s.global, nil
	}
}

// Enqueue appends a message to clID's poll queue; the max-queue rule applies (store KindLimit).
func (s *Server) Enqueue(clID, text, resData string) (EnqueuedMessage, error) {
	r, err := s.targetRegistry(clID)
	if err != nil {
		return EnqueuedMessage{}, err
	}
	if clID == "" {
		return EnqueuedMessage{}, ErrNeedRegistrar
	}
	m, err := r.Enqueue(clID, store.Message{Text: text, ResData: resData})
	if err != nil {
		return EnqueuedMessage{}, err //nolint:wrapcheck // typed *store.Error is inspected by callers
	}
	return EnqueuedMessage{Registrar: clID, ID: m.MsgID(), QDate: m.QDate, Text: m.Text}, nil
}

// EnqueueMessage validates and enqueues a poll message described by spec (payload, extension, panData, transfer,
// qDate). Malformed XML or unbound prefixes return a store KindSyntax error and nothing is queued. Enqueue is
// unchanged and remains the text-only form.
func (s *Server) EnqueueMessage(spec MessageSpec) (EnqueuedMessage, error) {
	r, err := s.targetRegistry(spec.Registrar)
	if err != nil {
		return EnqueuedMessage{}, err
	}
	if spec.Registrar == "" {
		return EnqueuedMessage{}, ErrNeedRegistrar
	}
	m, err := seed.MessageToStore(seed.Message{
		ClID: spec.Registrar, Msg: spec.Msg, ResData: spec.ResData, Ext: spec.Ext,
		Transfer: spec.Transfer, Pan: spec.PanData, QDate: seed.DateSpec(spec.QDate),
	}, s.clock.Now())
	if err != nil {
		return EnqueuedMessage{}, &store.Error{Kind: store.KindSyntax, Value: "qDate", Reason: err.Error()}
	}
	if err := validateMessage(m); err != nil {
		return EnqueuedMessage{}, err
	}
	m, err = r.EnqueueDated(spec.Registrar, m)
	if err != nil {
		return EnqueuedMessage{}, err //nolint:wrapcheck // typed *store.Error is inspected by callers
	}
	return EnqueuedMessage{Registrar: spec.Registrar, ID: m.MsgID(), QDate: m.QDate, Text: m.Text}, nil
}

// SetServerStatus adds a server* status to a domain.
func (s *Server) SetServerStatus(registrar, domain, status string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.SetServerStatus(domain, status) //nolint:wrapcheck // typed *store.Error
}

// ApprovePending approves the pending action of a domain and queues domain:panData (result 1, with the stored
// clTRID/svTRID) to the requester. registrar names the registry holding the pending action: the requester's own.
// That is also true for a transfer: the request ran in the requester's registry, so the pending record, the domain
// copy and both parties' queues live there and no cross-registry delivery is needed. Passing the sponsor under
// registrar scope addresses a registry where nothing is pending (KindNotFound).
func (s *Server) ApprovePending(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.ApprovePending(domain) //nolint:wrapcheck // typed *store.Error
}

// DenyPending drops the pending action of a domain and queues domain:panData (result 0) to the requester.
// registrar is resolved as for ApprovePending.
func (s *Server) DenyPending(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.DenyPending(domain) //nolint:wrapcheck // typed *store.Error
}

// ClearServerStatus removes a server* status from a domain.
func (s *Server) ClearServerStatus(registrar, domain, status string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.ClearServerStatus(domain, status) //nolint:wrapcheck // typed *store.Error
}

// LockDomain applies the registry operation to a domain; the sponsoring registrar is notified when the class is enabled.
func (s *Server) LockDomain(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.LockDomain(domain) //nolint:wrapcheck // typed *store.Error
}

// UnlockDomain applies the registry operation to a domain; the sponsoring registrar is notified when the class is enabled.
func (s *Server) UnlockDomain(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.UnlockDomain(domain) //nolint:wrapcheck // typed *store.Error
}

// SuspendDomain applies the registry operation to a domain; the sponsoring registrar is notified when the class is enabled.
func (s *Server) SuspendDomain(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.SuspendDomain(domain) //nolint:wrapcheck // typed *store.Error
}

// OpenVerificationCase opens a verification case on a domain of registrar's registry; see store.Registry.OpenCase.
func (s *Server) OpenVerificationCase(registrar, domain string, deactivation, deletion store.CaseDeadline) (store.VerificationCase, error) {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return store.VerificationCase{}, err
	}
	return r.OpenCase(domain, deactivation, deletion) //nolint:wrapcheck // typed *store.Error
}

// ReportVerificationCase closes the open verification case of a domain as a success report.
func (s *Server) ReportVerificationCase(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.ReportCase(domain) //nolint:wrapcheck // typed *store.Error
}

// ReinstateDomain applies the registry operation to a domain; the sponsoring registrar is notified when the class is enabled.
func (s *Server) ReinstateDomain(registrar, domain string) error {
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return err
	}
	return r.ReinstateDomain(domain) //nolint:wrapcheck // typed *store.Error
}

// CleanupContacts deletes every contact no domain references and notifies the sponsors (class contact_cleanup).
// Under registrar scope a non-empty registrar cleans only that registry and an empty one cleans every registry;
// under global scope a non-empty registrar limits the pass to that sponsor's contacts. It returns the deleted ids
// per sponsor. Stateless and connection scope return ErrStateless and ErrConnectionScope.
func (s *Server) CleanupContacts(registrar string) (map[string][]string, error) {
	if s.stateless() {
		return nil, ErrStateless
	}
	switch s.cfg.StateScope {
	case ScopeConnection:
		return nil, ErrConnectionScope
	case ScopeRegistrar:
		if registrar != "" {
			return s.registryFor(registrar).CleanupContacts("") //nolint:wrapcheck // typed *store.Error
		}
		s.regMu.Lock()
		regs := make([]*store.Registry, 0, len(s.byClID))
		for _, r := range s.byClID {
			regs = append(regs, r)
		}
		s.regMu.Unlock()
		out := map[string][]string{}
		for _, r := range regs {
			got, err := r.CleanupContacts("")
			if err != nil {
				return nil, err //nolint:wrapcheck // typed *store.Error
			}
			for k, v := range got {
				out[k] = append(out[k], v...)
			}
		}
		for _, v := range out {
			slices.Sort(v)
		}
		return out, nil
	default:
		return s.global.CleanupContacts(registrar) //nolint:wrapcheck // typed *store.Error
	}
}

// State returns the read-only dump: Clock{Start, Now, Mode} plus the registry in the seed schema with authInfo
// masked. Under ScopeConnection only Clock is returned.
func (s *Server) State(registrar string) (*seed.Seed, error) {
	if s.stateless() {
		return nil, ErrStateless
	}
	info := &seed.ClockInfo{
		Start: s.clockStart.Format(time.RFC3339),
		Now:   s.clock.Now().Format(time.RFC3339),
		Mode:  string(s.cfg.ClockMode),
	}
	if s.cfg.StateScope == ScopeConnection {
		return &seed.Seed{Clock: info}, nil
	}
	r, err := s.targetRegistry(registrar)
	if err != nil {
		return nil, err
	}
	out := seed.FromSnapshot(r.Snapshot(), true)
	out.Clock = info
	return out, nil
}

// ProfileInfo describes the active registry profile (D-12).
func (s *Server) ProfileInfo() profile.Info { return s.prof.Info() }

// ProfileNotes lists how profile defaults were resolved at startup (applied or overridden by the user).
func (s *Server) ProfileNotes() []string { return slices.Clone(s.profileNotes) }

// Metrics renders the Prometheus exposition text. Gauges are read-only: it takes registry read locks only (no
// settle, no cmdMu) so a scrape never changes state. Connection scope has no shared registry, so state gauges
// are omitted there, as in stateless mode.
func (s *Server) Metrics() []byte {
	return s.metrics.Render(s.gauges())
}

// Snapshot returns the typed metrics snapshot (read-only, same source as Metrics). It feeds the binary-only
// Prometheus collector and SimServer.Latency.
func (s *Server) Snapshot() metrics.Snapshot {
	return s.metrics.Snapshot(s.gauges())
}

// gauges gathers the read-only gauge values.
func (s *Server) gauges() metrics.Gauges {
	s.mu.Lock()
	g := metrics.Gauges{Sessions: s.liveConnsLocked()}
	s.mu.Unlock()
	if !s.stateless() {
		var regs []*store.Registry
		switch s.cfg.StateScope {
		case ScopeConnection:
		case ScopeRegistrar:
			s.regMu.Lock()
			for _, r := range s.byClID {
				regs = append(regs, r)
			}
			s.regMu.Unlock()
			g.State = &metrics.StateGauges{}
		default:
			regs = append(regs, s.global)
			g.State = &metrics.StateGauges{}
		}
		if g.State != nil {
			for _, r := range regs {
				st := r.Stats()
				g.State.Domains += st.Domains
				g.State.Contacts += st.Contacts
				g.State.Hosts += st.Hosts
				g.State.PollDepth += st.PollDepth
			}
			g.State.ClockUnix = s.clock.Now().Unix()
		}
	}
	return g
}
