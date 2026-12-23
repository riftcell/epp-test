// Package eppsim is the EPP simulator engine behind cmd/mock-epp-server. Stateful
// mode (default) runs a per-connection EPP session state machine; stateless mode is
// the v1.2.2-compatible handler. It is internal so it can change freely.
package eppsim

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/replay"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/internal/eppxsd"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/epp/record"
	"github.com/riftcell/epp-test/pkg/fault"
)

// Config configures a Server. Profile must have had ParseDurations called.
type Config struct {
	// Logf is the per-server log sink; nil means the global log.Printf (CLI behaviour).
	Logf func(format string, args ...any)

	// Version is the server build version reported by epp_mock_build_info; "" means "unknown".
	Version  string
	Profile  fault.FaultProfile
	MaxFrame int // maximum inbound frame payload; <= 0 means frame.DefaultMaxFrame
	Limits   Limits

	// Mode selects the dispatch path. "" means ModeStateful, so a library caller who
	// forgets Mode gets the same default as the CLI (CORE-01).
	Mode Mode
	// Auth configures login credential checking; ignored in stateless mode.
	Auth AuthConfig
	// StrictServices enforces login objURI/extURI negotiation; ignored in stateless mode.
	StrictServices bool

	// ClockStart is the virtual clock start, frozen or running (D-06/D-07). Zero means the real time when New runs, truncated to the second.
	ClockStart time.Time
	// RandSeed seeds every registry's PRNG for generated authInfo (D-09). The CLI picks and logs a random seed when none is given; library callers get seed 0 unless they set it.
	RandSeed uint64
	// StateScope selects registry sharing (D-11). "" means ScopeGlobal.
	StateScope StateScope
	// ServedTLDs are zones whose host names need an existing parent domain (D-03). Zones of stored domains are always added.
	ServedTLDs []string
	// DeleteGrace keeps a deleted domain in pendingDelete for this long on the virtual clock before it is
	// purged (D-01); domain:delete then answers 1001. 0 (or negative) deletes immediately with 1000.
	DeleteGrace time.Duration
	// Quarantine is the EURid-style quarantine length after a delete or expiry (restorable by renew, then
	// purged); <= 0 (or DurationNone) is off. It cannot be combined with an explicit RGP or DeleteGrace.
	Quarantine time.Duration

	// HostAttr accepts inline nameservers (domain:hostAttr, RFC 5731) on domain create and update. Off (default)
	// answers 2102.
	HostAttr bool
	// RestoreMode is how rgp:restore completes: "" or "report" (two-step: request, then report) or "request"
	// (op=request restores at once and a later op=report answers 2304).
	RestoreMode string
	// PollFormat is "" or "generic" (registry-neutral poll payloads) or "profile" (registry-specific payloads).
	PollFormat string
	// RGP enables the RFC 3915 redemption grace period (D-01): domain:delete answers 1001 and the domain passes
	// redemptionPeriod -> pendingDelete -> purge on the virtual clock, restorable via rgp:restore. RGP wins over
	// DeleteGrace (D-03). Ignored in stateless mode.
	RGP bool
	// RGPRedemption, RGPPendingDelete and RGPPendingRestore are the RGP periods (D-02); <= 0 means the default
	// (store.DefaultRGPRedemption 720h, store.DefaultRGPPendingDelete 120h, store.DefaultRGPPendingRestore 168h).
	RGPRedemption, RGPPendingDelete, RGPPendingRestore time.Duration
	// Grace enables the add/renew/auto-renew/transfer grace windows (Phase 21); it requires RGP (ErrGraceNeedsRGP).
	// Zero value = off (v1.3 behaviour).
	Grace bool
	// AddGrace, RenewGrace, AutoRenewGrace and TransferGrace are the grace durations; <= 0 means the ICANN default
	// (5d, 5d, 45d, 5d) when Grace is on.
	AddGrace, RenewGrace, AutoRenewGrace, TransferGrace time.Duration
	// ExDateMode is the expiry behaviour: "" or "off", "autorenew", "expire".
	ExDateMode string
	// TransferLock blocks transfer requests this long after create/transfer; 0 = no lock.
	TransferLock time.Duration
	// ContactTransfer enables contact transfer commands; false = off.
	ContactTransfer bool
	// PollEvents is a comma list of server-initiated poll classes: purge, expiry, autorenew, restore, status, registry_lock, registry_unlock, suspend, reinstate, contact_cleanup, all.
	// "" = none.
	PollEvents string
	// PollEventPanData attaches domain:panData to the registry_lock, registry_unlock, suspend and reinstate poll
	// messages (never contact_cleanup). Default off.
	PollEventPanData bool
	// PendingActions is a comma list of commands that become pending actions awaiting registry approval: create, renew, transfer, update, all. "" = none.
	PendingActions string
	// ContactCleanupInterval runs one contact cleanup each time the virtual clock crosses a multiple of this
	// interval from the clock start. 0 (or store.DurationNone) = off.
	ContactCleanupInterval time.Duration
	// ClockMode selects frozen (default, "") or running virtual time (D-01). Any value other than ClockRunning is frozen.
	ClockMode ClockMode
	// TransferWindow auto-approves pending domain transfers after this long on the virtual clock (D-03..D-05).
	// 0 (the library default) disables auto-approval; the CLI default is 15s.
	TransferWindow time.Duration
	// Seed is the starting world (Phase 12 D-01, D-07): loaded into the global registry at start and into every
	// registrar/connection registry when it is created. nil = empty. Ignored in stateless mode.
	Seed *seed.Seed
	// PollPiggyback adds <msgQ count id/> to every logged-in response while the session queue is non-empty (D-23, D-24).
	PollPiggyback bool
	// Fixtures is the immutable, validated response-fixture set (Phase 14), layered fault -> fixture -> replay -> profile -> core.
	// nil = none. Works in both modes; effect: core needs stateful mode (ErrFixtureEffectStateless).
	Fixtures *fixture.Set
	// Replay is a Phase 16 recording compiled into fixtures in NewServer (after the clock start is resolved) and layered
	// after Fixtures: fault -> fixtures -> replay -> profile -> core (D-09). nil = none. Pure: no store mutation (D-10).
	Replay *record.Recording
	// ReplaySource labels the recording in logs (usually its path).
	ReplaySource string
	// ReplayStrict answers an unmatched or exhausted classified command with 2400 instead of falling through (D-07).
	ReplayStrict bool
	// Record is the Phase 16 mock self-tap (D-18): every served exchange is redacted on write into it. nil = off.
	// Login, logout, hello and unclassified frames are never stored (record.Writer.Record decides).
	Record *record.Writer

	// RegistryProfile names the registry profile (Phase 15, PROF-01): "" or "generic" = RFC baseline (unchanged
	// behaviour), "nicat", "internetx", "eurid". Not the fault profile (Profile). Named profiles need ModeStateful.
	RegistryProfile string
	// TransferWindowExplicit marks TransferWindow as chosen by the user (flag, env or WithTransferWindow). A profile's
	// transfer default (nicat: immediate) then does not apply (D-07: explicit wins).
	TransferWindowExplicit bool
	// UserProfile is a user-defined profile loaded from a file by the CLI, so NewServer stays pure (D-11). It is
	// mutually exclusive with RegistryProfile, and a *Profile must not be shared between servers.
	UserProfile *profile.Profile
	// Explicit marks lifecycle settings the user set by flag, env or option; a profile default never overrides
	// them (D-19).
	Explicit ExplicitSettings
	// LifecycleDefaults applies the built-in profile's lifecycle default set (PROF-11). It needs a built-in profile
	// (or a profile file with a built-in base) and stateful mode; see CheckLifecycleDefaults.
	LifecycleDefaults bool
	// ExplicitSource labels where each Explicit setting came from ("flag", "env"); used only for the startup log.
	// Keys are the setting names listed in LifecycleSources. Missing keys read as "option".
	ExplicitSource map[string]string

	// ValidateResponses checks every generated response against the embedded schemas, logging and counting
	// failures; the wire bytes never change.
	ValidateResponses bool
	// ValidateRequests checks every request against the embedded schemas: off (default), warn (log and count,
	// process normally) or reject (answer 2001, keep the session, change nothing). Ignored in replay mode.
	ValidateRequests ValidateMode
	// XSDValidator replaces the embedded schema bundle for response and request checks (nil uses the bundle).
	XSDValidator eppxsd.Validator
	// ValidateReplayed extends the response check to replay output and user fixture files.
	ValidateReplayed bool
	// ResponseCheckHook receives each schema-invalid generated response (frame and "path: reason" issues). It
	// is the Go test helper sink and is nil in the CLI. Setting it turns the check on.
	ResponseCheckHook func(frame []byte, issues []string)

	nowFn func() time.Time // tests only: real-time source for ClockRunning; nil = time.Now
}

// ExplicitSettings marks lifecycle settings chosen explicitly by the user (true = a profile default never overrides it).
type ExplicitSettings struct {
	Grace, AddGrace, RenewGrace, AutoRenewGrace, TransferGrace, ExDateMode, TransferLock, ContactTransfer, HostAttr, RestoreMode, PollFormat, RGP, DeleteGrace, Quarantine bool
}

// ErrProfileConflict reports a registry profile combined with a profile file.
var ErrProfileConflict = errors.New("a registry profile and a profile file are mutually exclusive")

// CheckUserProfile validates a user profile for mode m; the CLI and NewServer share it.
func CheckUserProfile(p *profile.Profile, m Mode) error {
	if m == ModeStateless {
		return fmt.Errorf("profile %s %w", p.Name(), ErrProfileStateless)
	}
	return nil
}

// Server is an EPP simulator. Create it with New and run it with Serve.
type Server struct {
	logf   func(format string, args ...any)
	cfg    Config
	svTRID atomic.Int64
	auth   *authStore
	clock  *simtime.Clock

	global  *store.Registry
	regMu   sync.Mutex
	byClID  map[string]*store.Registry
	connSeq atomic.Int64

	faultProf  atomic.Pointer[fault.FaultProfile]     // runtime-swappable fault profile; Reset never touches it
	faultSeq   atomic.Uint64                          // per-connection fault sequence, separate from connSeq
	engineHook func(seq uint64, e *fault.FaultEngine) // test hook, set before Serve

	prof              *profile.Profile
	transferImmediate bool
	authInfoTTL       time.Duration
	authInfoTTLReason string
	profileNotes      []string
	lifecycleSources  []LifecycleSource

	fixtures      *fixture.Set
	replayStrict  bool
	replaySummary string
	fxCounts      *fixture.Counters // global and registrar scope; a leaf lock, never held while taking another lock

	clockStart time.Time // resolved virtual clock start; Reset returns the clock here

	// Lock order (Phase 12): resetMu -> cmdMu(W) -> mu -> regMu -> Registry.mu. Every stateful command
	// runs under cmdMu.RLock; Reset takes cmdMu.Lock, so it waits for in-flight commands and blocks new
	// ones. Nothing may call Reset while holding cmdMu.RLock.
	resetMu  sync.Mutex
	cmdMu    sync.RWMutex
	gen      atomic.Uint64 // reset generation; sessions from an older generation are dropped
	baseMu   sync.Mutex
	baseline *seed.Seed
	baseSnap store.Snapshot

	mu         sync.Mutex
	conns      map[net.Conn]*connRec
	sessCounts map[string]*sessionCounters
	metrics    *metrics.Set // observability counters (leaf lock)
	xsd        xsdState     // lazily built schema validator for the response self-check
	closing    bool
	wg         sync.WaitGroup
}

// ErrGraceNeedsRGP reports Config.Grace without Config.RGP (Phase 21 D-07).
var ErrGraceNeedsRGP = errors.New("grace statuses require RGP: --grace needs --rgp")

// ErrQuarantineConflict reports quarantine combined with an RGP or a delete grace.
var ErrQuarantineConflict = errors.New("quarantine and rgp delete grace cannot both be enabled (--quarantine with --rgp or --delete-grace)")

// lifecycleSet reports whether any Phase 21 lifecycle setting is non-zero.
func (c Config) lifecycleSet() bool {
	return c.Grace || c.AddGrace != 0 || c.RenewGrace != 0 || c.AutoRenewGrace != 0 || c.TransferGrace != 0 ||
		(c.ExDateMode != "" && c.ExDateMode != "off") || c.TransferLock != 0 || c.ContactTransfer || c.HostAttr || c.RestoreMode != "" || c.PollFormat != "" || c.PollEvents != "" || c.PollEventPanData || c.PendingActions != "" || c.ContactCleanupInterval != 0 || c.Quarantine != 0
}

// ErrProfileStateless reports that a named registry profile was combined with stateless mode (D-08).
var ErrProfileStateless = errors.New("requires --mode=stateful")

// CheckProfile resolves a registry profile name for mode m. The CLI calls it before startup (exit 2) and NewServer
// calls it again, so both report identical errors.
func CheckProfile(name string, m Mode) (*profile.Profile, error) {
	p, err := profile.Get(name)
	if err != nil {
		return nil, err //nolint:wrapcheck // profile.ErrUnknown text is the user-facing message
	}
	if !p.Generic() && m == ModeStateless {
		return nil, fmt.Errorf("profile %s %w", p.Name(), ErrProfileStateless)
	}
	return p, nil
}

// New returns a Server for cfg. It panics when cfg.Seed is invalid; use NewServer to get the error.
func New(cfg Config) *Server {
	s, err := NewServer(cfg)
	if err != nil {
		panic("eppsim.New: " + err.Error())
	}
	return s
}

// NewServer returns a Server for cfg, a *SeedError when cfg.Seed does not validate, or ErrFixtureEffectStateless
// when a fixture needs effect: core in stateless mode.
func NewServer(cfg Config) (*Server, error) {
	if cfg.Mode == "" {
		cfg.Mode = ModeStateful
	}
	if cfg.StateScope == "" {
		cfg.StateScope = ScopeGlobal
	}
	if cfg.ClockMode == "" {
		cfg.ClockMode = ClockFrozen
	}
	if cfg.ReplayStrict && cfg.Replay == nil {
		return nil, ErrReplayStrictNoReplay
	}
	logf := cfg.Logf
	if logf == nil {
		logf = log.Printf
	}
	var prof *profile.Profile
	var mergeNotes []string
	if cfg.LifecycleDefaults {
		if err := CheckLifecycleDefaults(cfg.RegistryProfile, cfg.UserProfile, cfg.Mode); err != nil {
			return nil, err
		}
	}
	applied := map[string]string{}
	var layers []lifecycleLayer
	if cfg.UserProfile != nil {
		if cfg.RegistryProfile != "" && cfg.RegistryProfile != "generic" {
			return nil, ErrProfileConflict
		}
		if err := CheckUserProfile(cfg.UserProfile, cfg.Mode); err != nil {
			return nil, err
		}
		prof = cfg.UserProfile
		if cfg.Mode != ModeStateless {
			if l := prof.Defaults().Lifecycle; l != nil {
				layers = append(layers, lifecycleLayer{label: "profile-file", owner: prof.Name(), set: l})
			}
			if cfg.LifecycleDefaults && prof.Base() != "generic" {
				if bp, err := profile.Get(prof.Base()); err == nil {
					if ls := bp.LifecycleSet(); ls != nil {
						layers = append(layers, lifecycleLayer{label: "lifecycle-defaults:" + bp.Name(), owner: bp.Name(), set: ls.Values})
					}
				}
			}
		}
	} else {
		var err error
		prof, err = CheckProfile(cfg.RegistryProfile, cfg.Mode)
		if err != nil {
			return nil, err
		}
		if cfg.LifecycleDefaults {
			if ls := prof.LifecycleSet(); ls != nil {
				layers = append(layers, lifecycleLayer{label: "lifecycle-defaults:" + prof.Name(), owner: prof.Name(), set: ls.Values})
			}
		}
	}
	if len(layers) > 0 {
		mergeNotes = mergeLifecycleLayers(&cfg, layers, applied)
	}
	if cfg.TransferLock == store.DurationNone {
		cfg.TransferLock = 0
	}
	if cfg.DeleteGrace == store.DurationNone {
		cfg.DeleteGrace = 0
	}
	if cfg.Quarantine == store.DurationNone {
		cfg.Quarantine = 0
	}
	if cfg.Mode != ModeStateless && cfg.Quarantine > 0 && (cfg.RGP || cfg.DeleteGrace > 0) {
		return nil, ErrQuarantineConflict
	}
	if cfg.Mode != ModeStateless && cfg.RGP && cfg.DeleteGrace > 0 {
		logf("mock-epp-server: warning: --delete-grace is ignored because --rgp is on")
	}
	if cfg.Mode == ModeStateless {
		if cfg.lifecycleSet() {
			logf("mock-epp-server: warning: lifecycle settings are ignored in stateless mode")
		}
	} else {
		if cfg.Grace && !cfg.RGP {
			if cfg.LifecycleDefaults {
				return nil, fmt.Errorf("--lifecycle-defaults (profile %s) turns grace on but rgp is off; drop --rgp=false or set --grace=false: %w", prof.Name(), ErrGraceNeedsRGP)
			}
			if prof.UserDefined() {
				return nil, fmt.Errorf("profile file (profile %s, source %s): grace is on but rgp is off in the profile and flags; set rgp: true in the profile or pass --rgp: %w", prof.Name(), prof.Source(), ErrGraceNeedsRGP)
			}
			return nil, ErrGraceNeedsRGP
		}
		if _, err := store.ParseExDateMode(cfg.ExDateMode); err != nil {
			return nil, fmt.Errorf("exdate mode: %w", err)
		}
		if _, err := store.ParseRestoreMode(cfg.RestoreMode); err != nil {
			return nil, fmt.Errorf("restore mode: %w", err)
		}
		if _, err := store.ParsePollFormat(cfg.PollFormat); err != nil {
			return nil, fmt.Errorf("poll format: %w", err)
		}
		if _, err := store.ParsePollEvents(cfg.PollEvents); err != nil {
			return nil, fmt.Errorf("poll events: %w", err)
		}
		if _, err := store.ParsePendingActions(cfg.PendingActions); err != nil {
			return nil, fmt.Errorf("pending actions: %w", err)
		}
	}
	if cfg.Fixtures != nil && cfg.Mode == ModeStateless {
		if cfg.Fixtures.HasEffect() {
			return nil, ErrFixtureEffectStateless
		}
		if cfg.Fixtures.UsesLogin() {
			logf("mock-epp-server: warning: fixtures with match.login never match in stateless mode (no session)")
		}
	}
	nowFn := cfg.nowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	start := cfg.ClockStart
	if start.IsZero() {
		start = nowFn().Truncate(time.Second)
	}
	prof = prof.WithLogf(logf)
	s := &Server{logf: logf, cfg: cfg, conns: make(map[net.Conn]*connRec), sessCounts: map[string]*sessionCounters{}, auth: newAuthStore(cfg.Auth),
		fixtures: cfg.Fixtures, fxCounts: fixture.NewCounters(), prof: prof, metrics: metrics.New(cfg.Version)}
	if cfg.ValidateResponses || cfg.ResponseCheckHook != nil || cfg.ValidateRequests == ValidateWarn || cfg.ValidateRequests == ValidateReject {
		s.metrics.EnableXSD()
	}
	fp := cfg.Profile
	s.faultProf.Store(&fp)
	s.profileNotes = append(s.profileNotes, mergeNotes...)
	d := prof.Defaults()
	if d.TransferImmediate {
		if cfg.TransferWindowExplicit {
			s.profileNotes = append(s.profileNotes, fmt.Sprintf("profile=%s: transfer=immediate overridden by user (--transfer-window=%s)", prof.Name(), cfg.TransferWindow))
		} else {
			s.transferImmediate = true
			s.profileNotes = append(s.profileNotes, fmt.Sprintf("profile=%s: set transfer=immediate (profile default)", prof.Name()))
		}
	}
	if d.AuthInfoTTL > 0 {
		s.authInfoTTL, s.authInfoTTLReason = d.AuthInfoTTL, d.AuthInfoTTLReason
		s.profileNotes = append(s.profileNotes, fmt.Sprintf("profile=%s: set auth-info-ttl=%s (profile default)", prof.Name(), d.AuthInfoTTL))
	}
	if cfg.LifecycleDefaults {
		if ttl, reason, owner, label, ok := lifecycleTTL(layers); ok {
			s.authInfoTTL, s.authInfoTTLReason = ttl, reason
			applied["auth-info-ttl"] = label
			s.profileNotes = append(s.profileNotes, fmt.Sprintf("profile=%s: set auth-info-ttl=%s (lifecycle-defaults)", owner, ttl))
		}
		s.lifecycleSources = buildLifecycleSources(cfg, s.authInfoTTL, applied)
	}
	if cfg.ClockMode == ClockRunning {
		s.clock = simtime.NewRunning(start, nowFn)
	} else {
		s.clock = simtime.New(start)
	}
	s.clockStart = s.clock.Now()
	if cfg.Replay != nil {
		res, err := replay.Compile(cfg.Replay, replay.Options{ClockStart: s.clockStart, Warn: func(m string) { logf("mock-epp-server: %s", m) }})
		if err != nil {
			return nil, fmt.Errorf("%w", err)
		}
		set, err := fixture.Combine(cfg.Fixtures, res.Set)
		if err != nil {
			return nil, fmt.Errorf("%w", err)
		}
		s.fixtures = set
		s.replayStrict = cfg.ReplayStrict
		s.replaySummary = res.Summary(cfg.ReplaySource, cfg.ReplayStrict)
	}
	s.byClID = map[string]*store.Registry{}
	if cfg.Mode != ModeStateless && cfg.Seed != nil {
		snap, err := cfg.Seed.Check(s.clockStart, s.registryOptions("global"))
		if err != nil {
			return nil, &SeedError{Err: err}
		}
		s.baseline = cfg.Seed
		s.baseSnap = snap
	}
	s.global = s.newRegistry("global")
	return s, nil
}

// Clock returns the server's virtual clock; Phase 12 clock control and tests advance it.
func (s *Server) Clock() *simtime.Clock { return s.clock }

func (s *Server) maxFrame() int {
	if s.cfg.MaxFrame <= 0 {
		return frame.DefaultMaxFrame
	}
	return s.cfg.MaxFrame
}

// track registers conn; it returns false when the server is shutting down.
func (s *Server) track(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.conns[conn] = &connRec{conn: conn}
	return true
}

func (s *Server) untrack(conn net.Conn) {
	s.mu.Lock()
	if rec := s.conns[conn]; rec != nil {
		s.finishRecLocked(rec)
	}
	delete(s.conns, conn)
	s.mu.Unlock()
}

// closeConnsLocked closes every tracked connection without latching shutdown (Reset uses this); caller holds s.mu.
func (s *Server) closeConnsLocked() {
	for c, rec := range s.conns {
		s.finishRecLocked(rec) // counters final before Reset returns
		_ = c.Close()          //nolint:errcheck // best-effort close, see CONVENTIONS.md §3
	}
}

// closeAll marks the server closing and closes every live connection.
func (s *Server) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	s.closeConnsLocked()
}

// Serve accepts connections on ln until ctx is cancelled, then closes ln and every
// live connection and waits for all handler goroutines. It returns nil after
// cancellation, otherwise the terminal accept error.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			s.logf("mock-epp-server: shutting down")
		case <-stop:
		}
		_ = ln.Close() //nolint:errcheck // best-effort close; unblocks Accept so the accept loop can exit
		s.closeAll()
	}()

	var sem chan struct{}
	if s.cfg.Limits.MaxSessions > 0 {
		sem = make(chan struct{}, s.cfg.Limits.MaxSessions)
	}

	var serveErr error
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if errors.Is(err, net.ErrClosed) {
				serveErr = err
				break
			}
			s.logf("mock-epp-server: accept error: %v", err)
			continue
		}
		if sem != nil {
			select {
			case sem <- struct{}{}:
			default:
				s.logf("mock-epp-server: refusing connection from %s: max sessions (%d) reached", conn.RemoteAddr(), s.cfg.Limits.MaxSessions)
				_ = conn.Close() //nolint:errcheck // refusing over-limit connection before the greeting
				continue
			}
		}
		if !s.track(conn) {
			if sem != nil {
				<-sem
			}
			_ = conn.Close() //nolint:errcheck // rejecting a connection during shutdown
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if sem != nil {
				defer func() { <-sem }()
			}
			defer s.untrack(conn)
			s.handleConn(conn)
		}()
	}

	close(stop)
	<-watcherDone
	s.wg.Wait()
	if ctx.Err() != nil {
		serveErr = nil // cancellation is the normal shutdown path
	}
	return serveErr
}

// DefaultTransferWindow is the CLI's -transfer-window default. The library default (Config.TransferWindow zero value)
// is 0: transfers stay pending until approved or rejected (nicat profile completes immediately).
const DefaultTransferWindow = 15 * time.Second

// Default RGP periods, exported for the CLI.
const (
	DefaultRGPRedemption     = store.DefaultRGPRedemption
	DefaultRGPPendingDelete  = store.DefaultRGPPendingDelete
	DefaultRGPPendingRestore = store.DefaultRGPPendingRestore
)

// ReplaySummary returns the one-line replay startup summary, or "" without replay.
func (s *Server) ReplaySummary() string { return s.replaySummary }

// FaultProfile returns a copy of the fault profile new connections will use.
func (s *Server) FaultProfile() fault.FaultProfile { return *s.faultProf.Load() }

// SetFaultProfile validates p and swaps it in atomically. Only connections accepted afterwards use it;
// open connections keep the engine they started with. On error the stored profile is unchanged.
func (s *Server) SetFaultProfile(p fault.FaultProfile) error {
	if err := p.ParseDurations(); err != nil {
		return fmt.Errorf("fault profile: %w", err)
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("fault profile: %w", err)
	}
	s.faultProf.Store(&p)
	return nil
}

// ClearFaultProfile removes all faults for connections accepted afterwards.
func (s *Server) ClearFaultProfile() { s.faultProf.Store(&fault.FaultProfile{}) }

// ValidateMode selects request schema validation: "off" (default), "warn" or "reject".
type ValidateMode string

const (
	// ValidateOff disables request schema validation.
	ValidateOff ValidateMode = "off"
	// ValidateWarn logs and counts schema-invalid requests but still serves them.
	ValidateWarn ValidateMode = "warn"
	// ValidateReject answers a schema-invalid request with 2001.
	ValidateReject ValidateMode = "reject"
)

// ParseValidateMode parses a request validation mode; the empty string means off.
func ParseValidateMode(s string) (ValidateMode, error) {
	switch ValidateMode(strings.TrimSpace(s)) {
	case "", ValidateOff:
		return ValidateOff, nil
	case ValidateWarn:
		return ValidateWarn, nil
	case ValidateReject:
		return ValidateReject, nil
	}
	return "", fmt.Errorf("unknown mode %q (want off, warn or reject)", s)
}
