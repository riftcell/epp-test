package epp

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"math"
	"net"
	"os"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/internal/eppxsd"
	"github.com/riftcell/epp-test/pkg/epp/record"
	"github.com/riftcell/epp-test/pkg/fault"
	madmin "github.com/riftcell/epp-test/pkg/mock/admin"
)

// Sentinel errors returned by the control methods; compare with errors.Is.
var (
	// ErrStateless: the operation needs stateful mode.
	ErrStateless = eppsim.ErrStateless
	// ErrRegistrarScopeRequired: ResetRegistrar needs WithStateScope("registrar").
	ErrRegistrarScopeRequired = eppsim.ErrRegistrarScopeRequired
	// ErrStrictAuthOff: SetPassword needs WithStrictAuth.
	ErrStrictAuthOff = eppsim.ErrStrictAuthOff
)

// SessionInfo is the Sessions result: cumulative per-registrar counters plus live session counts.
type SessionInfo = eppsim.SessionInfo

// SessionStats are the cumulative counters of one registrar plus its live session count.
type SessionStats = eppsim.SessionStats

// SimServer is the in-process stateful EPP simulator (OBJ-08). Unlike MockEPPServer it parses commands and keeps
// registry state; use it for behaviour tests, and MockEPPServer for scripted wire tests. Create with NewSimServer.
//
// SimServer is always stateful and always speaks mutual TLS: a stateless mode and a TLS-off option are deliberately
// not offered, because seed, reset and the admin API are stateful-only and adapters need TLS.
type SimServer struct {
	// ClientPool is the test CA pool; set it as RootCAs in the client's tls.Config.
	ClientPool *x509.CertPool
	// CAKey is the test CA private key; pass to GenerateClientCert for mTLS.
	CAKey *ecdsa.PrivateKey
	// CACert is the test CA certificate; pass to GenerateClientCert for mTLS.
	CACert *x509.Certificate

	srv   *eppsim.Server
	ln    net.Listener
	admin *admin.Server
}

// State is the GET /state model (seed schema, authInfo masked).
type State = seed.Seed

// MessageSpec describes a poll message with an optional payload for SimServer.EnqueueMessage.
type MessageSpec = eppsim.MessageSpec

// PanData is the pending-action payload of a MessageSpec.
type PanData = seed.PanData

// TransferData is the transfer payload of a MessageSpec.
type TransferData = seed.TransferData

// PollMessage is the result of Enqueue.
type PollMessage = eppsim.EnqueuedMessage

type simConfig struct {
	cfg         eppsim.Config
	requestMode string
	xsdDir      string
	seedFile    string
	seedYAML    []byte
	haveYAML    bool

	fixturesFile     string
	replayFile       string
	fixturesYAML     []byte
	haveFixturesYAML bool

	scope      string
	profile    *fault.FaultProfile
	admin      bool
	adminToken string
}

// SimOption configures NewSimServer.
type SimOption func(*simConfig)

// WithSeedFile loads the starting world from a YAML or JSON seed file.
func WithSeedFile(path string) SimOption { return func(c *simConfig) { c.seedFile = path } }

// WithFixturesFile loads response fixtures from a YAML file (Phase 14); file: bodies resolve relative to it.
// Fixtures are layered fault -> fixture -> replay -> profile -> core and are fixed for the server's lifetime.
func WithFixturesFile(path string) SimOption { return func(c *simConfig) { c.fixturesFile = path } }

// WithReplayFile loads a Phase 16 recording and replays its responses as fixtures (dates shifted to the virtual clock,
// trIDs restamped), layered fault -> fixture -> replay -> profile -> core. A load or compile error fails NewSimServer.
func WithReplayFile(path string) SimOption { return func(c *simConfig) { c.replayFile = path } }

// WithReplayStrict answers commands with no (or no more) recorded response with 2400 instead of falling through to
// the profile/core. It requires WithReplayFile; NewSimServer fails the test otherwise.
func WithReplayStrict() SimOption { return func(c *simConfig) { c.cfg.ReplayStrict = true } }

// DefaultTransferWindow is the mock-epp-server CLI's -transfer-window default (15s). NewSimServer defaults to 0
// (transfers stay pending until approved or rejected); to match the CLI use WithTransferWindow(epp.DefaultTransferWindow).
const DefaultTransferWindow = eppsim.DefaultTransferWindow

// WithFixturesYAML loads response fixtures from in-memory YAML; file: bodies are not available here.
func WithFixturesYAML(data []byte) SimOption {
	return func(c *simConfig) { c.fixturesYAML, c.haveFixturesYAML = data, true }
}

// WithSeedYAML loads the starting world from in-memory YAML or JSON seed bytes.
func WithSeedYAML(data []byte) SimOption {
	return func(c *simConfig) { c.seedYAML, c.haveYAML = data, true }
}

// WithClockStart sets the virtual clock start (default 2026-01-01T00:00:00Z).
func WithClockStart(t time.Time) SimOption { return func(c *simConfig) { c.cfg.ClockStart = t } }

// WithRunningClock makes virtual time advance with real time instead of staying frozen.
func WithRunningClock() SimOption {
	return func(c *simConfig) { c.cfg.ClockMode = eppsim.ClockRunning }
}

// WithStateScope selects registry sharing: "global" (default), "registrar" or "connection".
func WithStateScope(scope string) SimOption { return func(c *simConfig) { c.scope = scope } }

// WithStrictAuth enables login credential checking against users (login ID to password).
func WithStrictAuth(users map[string]string) SimOption {
	return func(c *simConfig) { c.cfg.Auth = eppsim.AuthConfig{Strict: true, Users: users} }
}

// WithProfile selects a registry profile (Phase 15): "generic" (default, the RFC baseline), "nicat", "internetx" or
// "eurid". Named profiles are modelled on public registry documentation: documentation-based, not OT&E-verified.
// The greeting svID carries that label. An unknown name fails NewSimServer with the same error as --profile.
// Profile defaults apply unless overridden: nicat completes transfers immediately unless WithTransferWindow is used.
func WithProfile(name string) SimOption { return func(c *simConfig) { c.cfg.RegistryProfile = name } }

// WithStrictServices enforces login objURI/extURI negotiation (2307) and undeclared extension use (2103).
func WithStrictServices() SimOption { return func(c *simConfig) { c.cfg.StrictServices = true } }

// ResponseTB is the part of testing.TB that WithValidateResponses needs; *testing.T and *testing.B satisfy it.
type ResponseTB interface {
	Helper()
	Errorf(format string, args ...any)
}

// WithValidateResponses checks every response the simulator generates against the embedded EPP schemas and
// fails tb through tb.Errorf, with the schema issue and the frame, when one is invalid. The wire bytes are never
// changed. A response to a schema-invalid request is not checked, and replay output, fixture files and
// fault-injected frames are skipped unless WithValidateReplayedResponses is also set.
func WithValidateResponses(tb ResponseTB) SimOption {
	return func(c *simConfig) {
		c.cfg.ValidateResponses = true
		c.cfg.ResponseCheckHook = func(frame []byte, issues []string) {
			tb.Helper()
			tb.Errorf("mock sent schema-invalid response: %s\nframe: %s", strings.Join(issues, "; "), frame)
		}
	}
}

// WithValidateReplayedResponses extends WithValidateResponses to replay output and user fixture files.
func WithValidateReplayedResponses() SimOption {
	return func(c *simConfig) { c.cfg.ValidateReplayed = true }
}

// WithValidateRequests checks every request against the embedded EPP schemas: "off" (default), "warn" (log and
// count, processing continues) or "reject" (answer 2001 with an extValue). Replay mode never validates requests.
// An unknown mode makes NewSimServer fail.
func WithValidateRequests(mode string) SimOption {
	return func(c *simConfig) { c.requestMode = mode }
}

// WithXSDDir loads every *.xsd in dir as extra schemas for response and request validation. A file whose
// targetNamespace matches a bundled schema replaces it. A missing directory or an unloadable schema makes
// NewSimServer fail.
func WithXSDDir(dir string) SimOption { return func(c *simConfig) { c.xsdDir = dir } }

// WithTransferWindow auto-approves pending transfers after d on the virtual clock (default 0, disabled).
// It overrides a profile's transfer default (for example nicat's immediate transfer), whatever the option order.
func WithTransferWindow(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.TransferWindow = d; c.cfg.TransferWindowExplicit = true }
}

// GraceNone disables one lifecycle duration (the literal "none"): pass it to WithGrace, WithTransferLock,
// WithDeleteGrace or WithRGPPeriods. Any other negative value keeps its v1.4 meaning (the default length).
const GraceNone = eppsim.DurationNone

// WithLifecycleDefaults applies the built-in profile's lifecycle default set (nicat, internetx or eurid): grace
// windows, transfer settings, expiry mode, authInfo validity and, for internetx, RGP. Every value comes from a
// ledger entry with its confidence; none is verified. Options that set the same setting win, in any order.
// It needs WithProfile with a built-in profile; NewSimServer fails otherwise. Default off; without it the simulator behaves as in v1.4.
func WithLifecycleDefaults() SimOption { return func(c *simConfig) { c.cfg.LifecycleDefaults = true } }

// WithDeleteGrace keeps deleted domains in pendingDelete for d on the virtual clock (default 0, immediate).
// GraceNone means off, like 0.
func WithDeleteGrace(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.DeleteGrace = d; c.cfg.Explicit.DeleteGrace = true }
}

// WithRGP enables the RFC 3915 redemption grace period (default off): delete answers 1001 and the domain enters
// redemptionPeriod, restorable with rgp:restore request/report; wins over WithDeleteGrace.
func WithRGP(on bool) SimOption {
	return func(c *simConfig) { c.cfg.RGP = on; c.cfg.Explicit.RGP = true }
}

// WithRGPPeriods sets the redemptionPeriod, pendingDelete and pendingRestore lengths on the virtual clock;
// a value <= 0 keeps the default (720h, 120h, 168h). GraceNone sets that period to none.
func WithRGPPeriods(redemption, pendingDelete, pendingRestore time.Duration) SimOption {
	return func(c *simConfig) {
		if redemption > 0 || redemption == GraceNone {
			c.cfg.RGPRedemption = redemption
		}
		if pendingDelete > 0 || pendingDelete == GraceNone {
			c.cfg.RGPPendingDelete = pendingDelete
		}
		if pendingRestore > 0 || pendingRestore == GraceNone {
			c.cfg.RGPPendingRestore = pendingRestore
		}
	}
}

// WithGrace enables the RFC 3915 grace statuses (addPeriod, renewPeriod, autoRenewPeriod, transferPeriod); it needs
// WithRGP(true), otherwise NewSimServer fails the test. A zero argument means "not given": it keeps the profile
// default (with WithLifecycleDefaults) or the ICANN default (5d, 5d, 45d, 5d). GraceNone turns that window off; a
// positive value sets it. Any other negative value keeps the ICANN default.
func WithGrace(add, renew, autoRenew, transfer time.Duration) SimOption {
	return func(c *simConfig) {
		c.cfg.Grace = true
		c.cfg.Explicit.Grace = true
		c.cfg.AddGrace, c.cfg.RenewGrace, c.cfg.AutoRenewGrace, c.cfg.TransferGrace = add, renew, autoRenew, transfer
		c.cfg.Explicit.AddGrace = add != 0
		c.cfg.Explicit.RenewGrace = renew != 0
		c.cfg.Explicit.AutoRenewGrace = autoRenew != 0
		c.cfg.Explicit.TransferGrace = transfer != 0
	}
}

// WithExpiryMode sets the behaviour when a domain reaches its exDate: "off" (default), "autorenew" or "expire".
func WithExpiryMode(mode string) SimOption {
	return func(c *simConfig) { c.cfg.ExDateMode = mode; c.cfg.Explicit.ExDateMode = true }
}

// WithTransferLock rejects transfer requests for d after create or transfer; 0 (default) and GraceNone = no lock.
// Any call, including 0, counts as explicit and beats a WithLifecycleDefaults value.
func WithTransferLock(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.TransferLock = d; c.cfg.Explicit.TransferLock = true }
}

// WithContactTransfer enables contact transfer commands (default off).
func WithContactTransfer() SimOption {
	return func(c *simConfig) { c.cfg.ContactTransfer = true; c.cfg.Explicit.ContactTransfer = true }
}

// WithHostAttr accepts inline nameservers (domain:hostAttr, RFC 5731) on domain create and update; default off,
// which answers 2102. WithLifecycleDefaults turns it on for the nicat and internetx profiles.
func WithHostAttr() SimOption {
	return func(c *simConfig) { c.cfg.HostAttr = true; c.cfg.Explicit.HostAttr = true }
}

// WithPollFormat selects how server-initiated poll messages are rendered: "generic" (default, registry-neutral
// payloads) or "profile" (the active registry profile's own payloads). Any other value makes the server fail
// to start.
func WithPollFormat(mode string) SimOption {
	return func(c *simConfig) { c.cfg.PollFormat = mode; c.cfg.Explicit.PollFormat = true }
}

// WithRestoreMode selects the rgp:restore flow: "report" (default; op=request enters pendingRestore and op=report
// completes it) or "request" (op=request restores at once and a later op=report answers 2304). Any other value
// makes the server fail to start.
func WithRestoreMode(mode string) SimOption {
	return func(c *simConfig) { c.cfg.RestoreMode = mode; c.cfg.Explicit.RestoreMode = true }
}

// WithPollEvents enables server-initiated poll messages for the given classes: purge, expiry, autorenew, restore,
// status, registry_lock, registry_unlock, suspend, reinstate, contact_cleanup or all (default none). Repeated calls add classes.
func WithPollEvents(classes ...string) SimOption {
	return func(c *simConfig) {
		if len(classes) == 0 {
			return
		}
		if c.cfg.PollEvents != "" {
			c.cfg.PollEvents += ","
		}
		c.cfg.PollEvents += strings.Join(classes, ",")
	}
}

// WithPollEventPanData attaches domain:panData to the registry_lock, registry_unlock, suspend and reinstate poll
// messages (never contact_cleanup). Default off.
func WithPollEventPanData() SimOption { return func(c *simConfig) { c.cfg.PollEventPanData = true } }

// WithPendingActions makes the given commands pending actions that wait for registry approval: create, renew,
// transfer, update or all (default none). Repeated calls add kinds.
func WithPendingActions(kinds ...string) SimOption {
	return func(c *simConfig) {
		if len(kinds) == 0 {
			return
		}
		if c.cfg.PendingActions != "" {
			c.cfg.PendingActions += ","
		}
		c.cfg.PendingActions += strings.Join(kinds, ",")
	}
}

// WithQuarantine turns on the EURid-style quarantine: a delete or an expiry (with exdate mode expire) freezes
// the domain for d, a renew by its sponsor restores it, and the end of the period purges it and queues one
// quarantine_purge poll message. 0 or GraceNone is off. It cannot be combined with WithRGP or WithDeleteGrace.
func WithQuarantine(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.Quarantine = d; c.cfg.Explicit.Quarantine = true }
}

// WithContactCleanupInterval runs one contact cleanup each time the virtual clock crosses a multiple of d from the
// clock start; 0 turns it off. Each deleted contact queues a contact_cleanup poll message when that class is enabled.
func WithContactCleanupInterval(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.ContactCleanupInterval = d }
}

// WithMaxDSRecords caps secDNS DS records per domain (default 8); more get 2306.
func WithMaxDSRecords(n int) SimOption { return func(c *simConfig) { c.cfg.Limits.MaxDSRecords = n } }

// WithRandSeed seeds the generated authInfo PRNG (default 0).
func WithRandSeed(seed uint64) SimOption { return func(c *simConfig) { c.cfg.RandSeed = seed } }

// WithPollPiggyback adds msgQ to every logged-in response while the poll queue is non-empty.
func WithPollPiggyback() SimOption { return func(c *simConfig) { c.cfg.PollPiggyback = true } }

// WithServedTLDs lists zones whose host names need an existing parent domain.
func WithServedTLDs(zones ...string) SimOption {
	return func(c *simConfig) { c.cfg.ServedTLDs = zones }
}

// WithIdleTimeout sets the per-session idle timeout (default 30s).
func WithIdleTimeout(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.Limits.IdleTimeout = d }
}

// WithFaultProfile applies a fault profile to every command.
func WithFaultProfile(p fault.FaultProfile) SimOption { return func(c *simConfig) { c.profile = &p } }

// WithLogger routes every log line of this SimServer (logins, faults, fixture warnings, admin serving) to f, for
// example t.Logf. Nothing then goes to the global logger. WithLogger and WithLogOutput set the same sink, so the
// last one applied wins. The sink is not called after the test's cleanup has finished.
func WithLogger(f func(format string, args ...any)) SimOption {
	return func(c *simConfig) { c.cfg.Logf = f }
}

// WithLogOutput routes this SimServer's log lines to w with the standard timestamp prefix. It sets the same sink as
// WithLogger: the last one applied wins. Without either option, lines go to the global logger (stderr by default).
func WithLogOutput(w io.Writer) SimOption {
	return func(c *simConfig) { c.cfg.Logf = log.New(w, "", log.LstdFlags).Printf }
}

// WithAdmin also starts the admin HTTP listener on 127.0.0.1:0; see AdminURL. An empty token is allowed on loopback.
func WithAdmin(token string) SimOption {
	return func(c *simConfig) { c.admin, c.adminToken = true, token }
}

// NewSimServer starts the stateful simulator on 127.0.0.1:0 with the same mutual-TLS test CA as NewMockEPPServer.
// t.Cleanup tears everything down; do not close it manually.
//
// Defaults (these differ from the mock-epp-server CLI on purpose): clock frozen at 2026-01-01T00:00:00Z, global
// state scope, rand seed 0, transfer window 0, delete grace 0, permissive auth, empty seed, and a 30s session idle
// timeout so a stuck test cannot leak a session forever. An invalid option, seed or fixture file fails the test via
// t.Fatal and reports every problem.
func NewSimServer(t interface {
	Helper()
	Fatal(...any)
	Cleanup(func())
}, opts ...SimOption) *SimServer {
	t.Helper()

	sc := &simConfig{}
	sc.cfg.ClockStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sc.cfg.Limits = eppsim.DefaultLimits()
	sc.cfg.Limits.IdleTimeout = 30 * time.Second
	for _, o := range opts {
		o(sc)
	}

	if sc.xsdDir != "" {
		v, _, err := eppxsd.NewWithExtra(os.DirFS(sc.xsdDir))
		if err != nil {
			t.Fatal("NewSimServer: WithXSDDir: ", err)
		}
		sc.cfg.XSDValidator = v
	}
	if sc.requestMode != "" {
		m, err := eppsim.ParseValidateMode(sc.requestMode)
		if err != nil {
			t.Fatal("NewSimServer: WithValidateRequests: ", err)
		}
		sc.cfg.ValidateRequests = m
	}
	if sc.scope != "" {
		scope, err := eppsim.ParseStateScope(sc.scope)
		if err != nil {
			t.Fatal("NewSimServer: ", err)
		}
		sc.cfg.StateScope = scope
	}
	if sc.profile != nil {
		if err := sc.profile.ParseDurations(); err != nil {
			t.Fatal("NewSimServer: fault profile: ", err)
		}
		sc.cfg.Profile = *sc.profile
	}
	switch {
	case sc.haveYAML:
		sd, err := seed.Parse("WithSeedYAML", sc.seedYAML)
		if err != nil {
			t.Fatal("NewSimServer: ", err)
		}
		sc.cfg.Seed = sd
	case sc.seedFile != "":
		sd, err := seed.LoadFile(sc.seedFile)
		if err != nil {
			t.Fatal("NewSimServer: ", err)
		}
		sc.cfg.Seed = sd
	}

	logf := sc.cfg.Logf
	if logf == nil {
		logf = log.Printf
		sc.cfg.Logf = logf
	}

	var (
		fx    *fixture.Set
		fxErr error
		warns []string
	)
	switch {
	case sc.haveFixturesYAML:
		fx, warns, fxErr = fixture.Parse("WithFixturesYAML", sc.fixturesYAML)
	case sc.fixturesFile != "":
		fx, warns, fxErr = fixture.LoadFile(sc.fixturesFile)
	}
	if fxErr != nil {
		t.Fatal("NewSimServer: ", fxErr)
	}
	for _, w := range warns {
		logf("NewSimServer: fixture warning: %s", w) // warnings are logged, never fatal
	}
	sc.cfg.Fixtures = fx
	if sc.replayFile != "" {
		rec, rerr := record.LoadFile(sc.replayFile)
		if rerr != nil {
			t.Fatal("NewSimServer: ", rerr)
		}
		sc.cfg.Replay, sc.cfg.ReplaySource = rec, sc.replayFile
	}

	srv, err := eppsim.NewServer(sc.cfg)
	if err != nil {
		t.Fatal("NewSimServer: ", err)
	}

	cert, pool, caKey, caCert, err := generateTestCert()
	if err != nil {
		t.Fatal("NewSimServer: generateTestCert:", err)
	}
	serverTLS := &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
		MinVersion:   tls.VersionTLS12,
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", serverTLS)
	if err != nil {
		t.Fatal("NewSimServer: tls.Listen:", err)
	}

	sim := &SimServer{ClientPool: pool, CAKey: caKey, CACert: caCert, srv: srv, ln: ln}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()

	if sc.admin {
		a, aerr := admin.Start("127.0.0.1:0", srv, admin.Options{Token: sc.adminToken, Logf: logf})
		if aerr != nil {
			cancel()
			if derr := <-done; derr != nil && !errors.Is(derr, context.Canceled) {
				logf("simulator serve: %v", derr)
			}
			t.Fatal("NewSimServer: admin: ", aerr)
		}
		sim.admin = a
	}

	t.Cleanup(func() {
		cancel()
		if derr := <-done; derr != nil && !errors.Is(derr, context.Canceled) {
			logf("simulator serve: %v", derr)
		}
		if sim.admin != nil {
			sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer scancel()
			_ = sim.admin.Shutdown(sctx) //nolint:errcheck // best-effort close in Cleanup, see CONVENTIONS.md §3
		}
	})
	return sim
}

// Addr returns the TLS listen address (host:port).
func (s *SimServer) Addr() string { return s.ln.Addr().String() }

// AdminURL returns the admin base URL ("http://127.0.0.1:PORT"), or "" without WithAdmin.
func (s *SimServer) AdminURL() string {
	if s.admin == nil {
		return ""
	}
	return "http://" + s.admin.Addr()
}

// Reset restores the startup seed, clock and counters and closes open sessions.
func (s *SimServer) Reset() error { return s.srv.Reset() } //nolint:wrapcheck // thin delegate

// ResetWithSeed validates yamlOrJSON, makes it the new baseline and resets to it.
func (s *SimServer) ResetWithSeed(yamlOrJSON []byte) error {
	sd, err := seed.Parse("ResetWithSeed", yamlOrJSON)
	if err != nil {
		return err //nolint:wrapcheck // seed errors list every problem already
	}
	return s.srv.ResetWithSeed(sd) //nolint:wrapcheck // thin delegate
}

// Now returns the virtual clock time.
func (s *SimServer) Now() time.Time { return s.srv.Now() }

// Advance moves the virtual clock forward by d; negative durations are an error.
func (s *SimServer) Advance(d time.Duration) (time.Time, error) {
	return s.srv.Advance(d) //nolint:wrapcheck // thin delegate
}

// AdvanceBy moves the clock by an offset spec such as "+36h" or "+1y" (m means months).
func (s *SimServer) AdvanceBy(spec string) (time.Time, error) {
	return s.srv.AdvanceBy(spec) //nolint:wrapcheck // thin delegate
}

// SetClock sets the virtual clock; it may move backwards.
func (s *SimServer) SetClock(t time.Time) (time.Time, error) {
	return s.srv.SetClock(t) //nolint:wrapcheck // thin delegate
}

// Enqueue adds a poll message with the given text for registrar clID.
func (s *SimServer) Enqueue(clID, text string) (PollMessage, error) {
	return s.srv.Enqueue(clID, text, "") //nolint:wrapcheck // thin delegate
}

// EnqueueMessage adds a poll message with an optional payload (resData, ext, panData, transfer, qDate). It
// refuses malformed XML and unbound namespace prefixes with an error.
func (s *SimServer) EnqueueMessage(spec MessageSpec) (PollMessage, error) {
	return s.srv.EnqueueMessage(spec) //nolint:wrapcheck // thin delegate
}

// SetServerStatus adds a server-set status (for example serverHold) to a domain.
func (s *SimServer) SetServerStatus(registrar, domain, status string) error {
	return s.srv.SetServerStatus(registrar, domain, status) //nolint:wrapcheck // thin delegate
}

// ClearServerStatus removes a server-set status from a domain.
func (s *SimServer) ClearServerStatus(registrar, domain, status string) error {
	return s.srv.ClearServerStatus(registrar, domain, status) //nolint:wrapcheck // thin delegate
}

// LockDomain applies a registry lock to a domain: the three server*Prohibited statuses are added and, when the
// registry_lock poll class is enabled, the sponsoring registrar gets one message. A second lock is refused.
func (s *SimServer) LockDomain(registrar, domain string) error {
	return s.srv.LockDomain(registrar, domain) //nolint:wrapcheck // thin delegate
}

// UnlockDomain removes a registry lock set by LockDomain or a seed.
func (s *SimServer) UnlockDomain(registrar, domain string) error {
	return s.srv.UnlockDomain(registrar, domain) //nolint:wrapcheck // thin delegate
}

// SuspendDomain adds serverHold to a domain and, when the suspend poll class is enabled, notifies the sponsor.
func (s *SimServer) SuspendDomain(registrar, domain string) error {
	return s.srv.SuspendDomain(registrar, domain) //nolint:wrapcheck // thin delegate
}

// ReinstateDomain lifts a suspension set by SuspendDomain or a seed.
func (s *SimServer) ReinstateDomain(registrar, domain string) error {
	return s.srv.ReinstateDomain(registrar, domain) //nolint:wrapcheck // thin delegate
}

// VerificationDeadline is one deadline of a verification case: At is an absolute time and wins when non-zero,
// otherwise After counts from the opening (deactivation) or from the deactivation time (deletion). The zero
// value is unset.
type VerificationDeadline struct {
	After time.Duration
	At    time.Time
}

// VerificationCase describes an opened verification case: serverHold is applied at Deactivation and the domain
// is deleted at Deletion, both on the virtual clock.
type VerificationCase struct {
	Domain       string
	Opened       time.Time
	Deactivation time.Time
	Deletion     time.Time
}

// OpenVerificationCase opens a verification case on domain. With both deadlines unset the profile defaults
// apply; without defaults that is an error. A second open on the same domain is refused.
func (s *SimServer) OpenVerificationCase(registrar, domain string, deactivation, deletion VerificationDeadline) (VerificationCase, error) {
	vc, err := s.srv.OpenVerificationCase(registrar, domain,
		store.CaseDeadline{After: deactivation.After, At: deactivation.At},
		store.CaseDeadline{After: deletion.After, At: deletion.At})
	if err != nil {
		return VerificationCase{}, err //nolint:wrapcheck // typed *store.Error
	}
	return VerificationCase{Domain: domain, Opened: vc.Opened, Deactivation: vc.Deactivate, Deletion: vc.Delete}, nil
}

// ReportVerificationCase closes the open case of domain as a success report from the registrant.
func (s *SimServer) ReportVerificationCase(registrar, domain string) error {
	return s.srv.ReportVerificationCase(registrar, domain) //nolint:wrapcheck // thin delegate
}

// ApprovePending approves the pending action of domain (see WithPendingActions) and queues domain:panData with
// paResult true and the stored clTRID/svTRID to the requester. registrar is the requesting registrar (registry
// selector under registrar scope, ignored otherwise). Nothing pending is an error.
func (s *SimServer) ApprovePending(registrar, domain string) error {
	return s.srv.ApprovePending(registrar, domain) //nolint:wrapcheck // thin delegate
}

// DenyPending drops the pending action of domain and queues domain:panData with paResult false to the requester.
func (s *SimServer) DenyPending(registrar, domain string) error {
	return s.srv.DenyPending(registrar, domain) //nolint:wrapcheck // thin delegate
}

// CleanupContacts deletes every contact no domain references and returns the deleted ids per sponsoring registrar.
// When the contact_cleanup poll class is enabled each deletion notifies the sponsor. A non-empty registrar limits
// the pass to that registrar; stateless and connection scope return an error.
func (s *SimServer) CleanupContacts(registrar string) (map[string][]string, error) {
	return s.srv.CleanupContacts(registrar) //nolint:wrapcheck // thin delegate
}

// State exports the current registry (authInfo masked); registrar selects a registry under registrar scope.
func (s *SimServer) State(registrar string) (*State, error) {
	return s.srv.State(registrar) //nolint:wrapcheck // thin delegate
}

// ResetRegistrar restores one registrar's registry to the startup seed and closes only that registrar's sessions;
// other registrars are untouched. It needs WithStateScope("registrar") (ErrRegistrarScopeRequired otherwise).
func (s *SimServer) ResetRegistrar(clID string) error {
	return s.srv.ResetRegistrar(clID) //nolint:wrapcheck // thin delegate
}

// Settle applies every time-driven transition that is due on the virtual clock (transfer windows, grace periods,
// expiry) without waiting for the next command. It covers the live registries only: under connection scope, that is
// the registries of currently open sessions.
func (s *SimServer) Settle() error { return s.srv.Settle() } //nolint:wrapcheck // thin delegate

// SetPassword changes the login password of registrar clID at runtime. It needs WithStrictAuth (ErrStrictAuthOff
// otherwise); the old password stops working for new logins.
func (s *SimServer) SetPassword(clID, pw string) error {
	return s.srv.SetPassword(clID, pw) //nolint:wrapcheck // thin delegate
}

// Sessions reports per-registrar login, logout and disconnect counters (cumulative since start) and the number of
// live sessions.
func (s *SimServer) Sessions() SessionInfo { return s.srv.Sessions() }

// Metrics returns the Prometheus text exposition of the simulator counters and the command latency histogram, as
// served by the admin /metrics route.
func (s *SimServer) Metrics() []byte { return s.srv.Metrics() }

// Latency returns the command latency histograms (epp_mock_command_duration_seconds) recorded so far, the same shape
// eppmock's Latency returns. hello is excluded. It needs no HTTP and does not import any Prometheus library.
func (s *SimServer) Latency() madmin.LatencySnapshot {
	snap := s.srv.Snapshot().Latency
	out := madmin.LatencySnapshot{Series: make([]madmin.LatencySeries, 0, len(snap))}
	for _, ls := range snap {
		buckets := make([]madmin.LatencyBucket, 0, len(metrics.LatencyBuckets)+1)
		for i, ub := range metrics.LatencyBuckets {
			buckets = append(buckets, madmin.LatencyBucket{UpperBound: ub, Count: ls.Cumulative[i]})
		}
		buckets = append(buckets, madmin.LatencyBucket{UpperBound: math.Inf(1), Count: ls.Count})
		out.Series = append(out.Series, madmin.LatencySeries{
			Command: ls.Command, ResultClass: ls.ResultClass, Buckets: buckets, Count: ls.Count, Sum: ls.Sum,
		})
	}
	return out
}
