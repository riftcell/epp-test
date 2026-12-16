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
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/epp/record"
	"github.com/riftcell/epp-test/pkg/fault"
)

// Config configures a Server. Profile must have had ParseDurations called.
type Config struct {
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
	// PollEvents is a comma list of server-initiated poll classes: purge, expiry, autorenew, restore, status, all.
	// "" = none.
	PollEvents string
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

	nowFn func() time.Time // tests only: real-time source for ClockRunning; nil = time.Now
}

// ExplicitSettings marks lifecycle settings chosen explicitly by the user (true = a profile default never overrides it).
type ExplicitSettings struct {
	Grace, AddGrace, RenewGrace, AutoRenewGrace, TransferGrace, ExDateMode, TransferLock, ContactTransfer, RGP, DeleteGrace bool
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

// mergeProfileLifecycle applies the profile's lifecycle defaults to cfg unless explicitly set, returning notes.
func mergeProfileLifecycle(cfg *Config, p *profile.Profile) []string {
	l := p.Defaults().Lifecycle
	if l == nil {
		return nil
	}
	var notes []string
	name := p.Name()
	apply := func(flag string, explicit bool, set bool, pv, cv any, assign func()) {
		if !set {
			return
		}
		if explicit {
			notes = append(notes, fmt.Sprintf("profile=%s: %s=%v overridden by user (--%s=%v)", name, flag, pv, flag, cv))
			return
		}
		assign()
		notes = append(notes, fmt.Sprintf("profile=%s: set %s=%v (profile default)", name, flag, pv))
	}
	e := cfg.Explicit
	if l.Grace != nil {
		apply("grace", e.Grace, true, *l.Grace, cfg.Grace, func() { cfg.Grace = *l.Grace })
	}
	if l.AddGrace != nil {
		apply("add-grace", e.AddGrace, true, *l.AddGrace, cfg.AddGrace, func() { cfg.AddGrace = *l.AddGrace })
	}
	if l.RenewGrace != nil {
		apply("renew-grace", e.RenewGrace, true, *l.RenewGrace, cfg.RenewGrace, func() { cfg.RenewGrace = *l.RenewGrace })
	}
	if l.AutoRenewGrace != nil {
		apply("autorenew-grace", e.AutoRenewGrace, true, *l.AutoRenewGrace, cfg.AutoRenewGrace, func() { cfg.AutoRenewGrace = *l.AutoRenewGrace })
	}
	if l.TransferGrace != nil {
		apply("transfer-grace", e.TransferGrace, true, *l.TransferGrace, cfg.TransferGrace, func() { cfg.TransferGrace = *l.TransferGrace })
	}
	if l.ExDateMode != nil {
		apply("exdate-mode", e.ExDateMode, true, *l.ExDateMode, cfg.ExDateMode, func() { cfg.ExDateMode = *l.ExDateMode })
	}
	if l.TransferLock != nil {
		apply("transfer-lock", e.TransferLock, true, *l.TransferLock, cfg.TransferLock, func() { cfg.TransferLock = *l.TransferLock })
	}
	if l.ContactTransfer != nil {
		apply("contact-transfer", e.ContactTransfer, true, *l.ContactTransfer, cfg.ContactTransfer, func() { cfg.ContactTransfer = *l.ContactTransfer })
	}
	if l.RGP != nil {
		apply("rgp", e.RGP, true, *l.RGP, cfg.RGP, func() { cfg.RGP = *l.RGP })
	}
	if l.DeleteGrace != nil {
		apply("delete-grace", e.DeleteGrace, true, *l.DeleteGrace, cfg.DeleteGrace, func() { cfg.DeleteGrace = *l.DeleteGrace })
	}
	return notes
}

// Server is an EPP simulator. Create it with New and run it with Serve.
type Server struct {
	cfg    Config
	svTRID atomic.Int64
	auth   *authStore
	clock  *simtime.Clock

	global  *store.Registry
	regMu   sync.Mutex
	byClID  map[string]*store.Registry
	connSeq atomic.Int64

	prof              *profile.Profile
	transferImmediate bool
	authInfoTTL       time.Duration
	authInfoTTLReason string
	profileNotes      []string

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

	mu      sync.Mutex
	conns   map[net.Conn]struct{}
	metrics *metrics.Set // observability counters (leaf lock)
	closing bool
	wg      sync.WaitGroup
}

// ErrGraceNeedsRGP reports Config.Grace without Config.RGP (Phase 21 D-07).
var ErrGraceNeedsRGP = errors.New("grace statuses require RGP: --grace needs --rgp")

// lifecycleSet reports whether any Phase 21 lifecycle setting is non-zero.
func (c Config) lifecycleSet() bool {
	return c.Grace || c.AddGrace != 0 || c.RenewGrace != 0 || c.AutoRenewGrace != 0 || c.TransferGrace != 0 ||
		(c.ExDateMode != "" && c.ExDateMode != "off") || c.TransferLock != 0 || c.ContactTransfer || c.PollEvents != ""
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
	var prof *profile.Profile
	var mergeNotes []string
	if cfg.UserProfile != nil {
		if cfg.RegistryProfile != "" && cfg.RegistryProfile != "generic" {
			return nil, ErrProfileConflict
		}
		if err := CheckUserProfile(cfg.UserProfile, cfg.Mode); err != nil {
			return nil, err
		}
		prof = cfg.UserProfile
		if cfg.Mode != ModeStateless {
			mergeNotes = mergeProfileLifecycle(&cfg, prof)
		}
	} else {
		var err error
		prof, err = CheckProfile(cfg.RegistryProfile, cfg.Mode)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Mode != ModeStateless && cfg.RGP && cfg.DeleteGrace > 0 {
		log.Printf("mock-epp-server: warning: --delete-grace is ignored because --rgp is on")
	}
	if cfg.Mode == ModeStateless {
		if cfg.lifecycleSet() {
			log.Printf("mock-epp-server: warning: lifecycle settings are ignored in stateless mode")
		}
	} else {
		if cfg.Grace && !cfg.RGP {
			if prof.UserDefined() {
				return nil, fmt.Errorf("profile file (profile %s, source %s): grace is on but rgp is off in the profile and flags; set rgp: true in the profile or pass --rgp: %w", prof.Name(), prof.Source(), ErrGraceNeedsRGP)
			}
			return nil, ErrGraceNeedsRGP
		}
		if _, err := store.ParseExDateMode(cfg.ExDateMode); err != nil {
			return nil, fmt.Errorf("exdate mode: %w", err)
		}
		if _, err := store.ParsePollEvents(cfg.PollEvents); err != nil {
			return nil, fmt.Errorf("poll events: %w", err)
		}
	}
	if cfg.Fixtures != nil && cfg.Mode == ModeStateless {
		if cfg.Fixtures.HasEffect() {
			return nil, ErrFixtureEffectStateless
		}
		if cfg.Fixtures.UsesLogin() {
			log.Printf("mock-epp-server: warning: fixtures with match.login never match in stateless mode (no session)")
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
	s := &Server{cfg: cfg, conns: make(map[net.Conn]struct{}), auth: newAuthStore(cfg.Auth),
		fixtures: cfg.Fixtures, fxCounts: fixture.NewCounters(), prof: prof, metrics: metrics.New(cfg.Version)}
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
	if cfg.ClockMode == ClockRunning {
		s.clock = simtime.NewRunning(start, nowFn)
	} else {
		s.clock = simtime.New(start)
	}
	s.clockStart = s.clock.Now()
	if cfg.Replay != nil {
		res, err := replay.Compile(cfg.Replay, replay.Options{ClockStart: s.clockStart, Warn: func(m string) { log.Printf("mock-epp-server: %s", m) }})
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
	s.conns[conn] = struct{}{}
	return true
}

func (s *Server) untrack(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

// closeConnsLocked closes every tracked connection without latching shutdown (Reset uses this); caller holds s.mu.
func (s *Server) closeConnsLocked() {
	for c := range s.conns {
		_ = c.Close() //nolint:errcheck // best-effort close, see CONVENTIONS.md §3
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
			log.Printf("mock-epp-server: shutting down")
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
			log.Printf("mock-epp-server: accept error: %v", err)
			continue
		}
		if sem != nil {
			select {
			case sem <- struct{}{}:
			default:
				log.Printf("mock-epp-server: refusing connection from %s: max sessions (%d) reached", conn.RemoteAddr(), s.cfg.Limits.MaxSessions)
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
