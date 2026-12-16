package epp

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"log"
	"net"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/pkg/epp/record"
	"github.com/riftcell/epp-test/pkg/fault"
)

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

// PollMessage is the result of Enqueue.
type PollMessage = eppsim.EnqueuedMessage

type simConfig struct {
	cfg      eppsim.Config
	seedFile string
	seedYAML []byte
	haveYAML bool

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

// WithTransferWindow auto-approves pending transfers after d on the virtual clock (default 0, disabled).
// It overrides a profile's transfer default (for example nicat's immediate transfer), whatever the option order.
func WithTransferWindow(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.TransferWindow = d; c.cfg.TransferWindowExplicit = true }
}

// WithDeleteGrace keeps deleted domains in pendingDelete for d on the virtual clock (default 0, immediate).
func WithDeleteGrace(d time.Duration) SimOption { return func(c *simConfig) { c.cfg.DeleteGrace = d } }

// WithRGP enables the RFC 3915 redemption grace period (default off): delete answers 1001 and the domain enters
// redemptionPeriod, restorable with rgp:restore request/report; wins over WithDeleteGrace.
func WithRGP(on bool) SimOption { return func(c *simConfig) { c.cfg.RGP = on } }

// WithRGPPeriods sets the redemptionPeriod, pendingDelete and pendingRestore lengths on the virtual clock;
// a value <= 0 keeps the default (720h, 120h, 168h).
func WithRGPPeriods(redemption, pendingDelete, pendingRestore time.Duration) SimOption {
	return func(c *simConfig) {
		if redemption > 0 {
			c.cfg.RGPRedemption = redemption
		}
		if pendingDelete > 0 {
			c.cfg.RGPPendingDelete = pendingDelete
		}
		if pendingRestore > 0 {
			c.cfg.RGPPendingRestore = pendingRestore
		}
	}
}

// WithGrace enables the RFC 3915 grace statuses (addPeriod, renewPeriod, autoRenewPeriod, transferPeriod); it needs
// WithRGP(true), otherwise NewSimServer fails the test. A value <= 0 keeps the ICANN default (5d, 5d, 45d, 5d).
func WithGrace(add, renew, autoRenew, transfer time.Duration) SimOption {
	return func(c *simConfig) {
		c.cfg.Grace = true
		c.cfg.AddGrace, c.cfg.RenewGrace, c.cfg.AutoRenewGrace, c.cfg.TransferGrace = add, renew, autoRenew, transfer
	}
}

// WithExpiryMode sets the behaviour when a domain reaches its exDate: "off" (default), "autorenew" or "expire".
func WithExpiryMode(mode string) SimOption { return func(c *simConfig) { c.cfg.ExDateMode = mode } }

// WithTransferLock rejects transfer requests for d after create or transfer; 0 (default) = no lock.
func WithTransferLock(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.TransferLock = d }
}

// WithContactTransfer enables contact transfer commands (default off).
func WithContactTransfer() SimOption { return func(c *simConfig) { c.cfg.ContactTransfer = true } }

// WithPollEvents enables server-initiated poll messages for the given classes: purge, expiry, autorenew, restore,
// status or all (default none). Repeated calls add classes.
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
		log.Printf("NewSimServer: fixture warning: %s", w) // warnings are logged, never fatal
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
		a, aerr := admin.Start("127.0.0.1:0", srv, admin.Options{Token: sc.adminToken})
		if aerr != nil {
			cancel()
			<-done
			t.Fatal("NewSimServer: admin: ", aerr)
		}
		sim.admin = a
	}

	t.Cleanup(func() {
		cancel()
		<-done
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

// SetServerStatus adds a server-set status (for example serverHold) to a domain.
func (s *SimServer) SetServerStatus(registrar, domain, status string) error {
	return s.srv.SetServerStatus(registrar, domain, status) //nolint:wrapcheck // thin delegate
}

// ClearServerStatus removes a server-set status from a domain.
func (s *SimServer) ClearServerStatus(registrar, domain, status string) error {
	return s.srv.ClearServerStatus(registrar, domain, status) //nolint:wrapcheck // thin delegate
}

// State exports the current registry (authInfo masked); registrar selects a registry under registrar scope.
func (s *SimServer) State(registrar string) (*State, error) {
	return s.srv.State(registrar) //nolint:wrapcheck // thin delegate
}
