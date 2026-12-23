package rri

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"time"

	"github.com/riftcell/epp-test/pkg/fault"
)

// SimServer is the in-process stateful RRI simulator. Unlike MockRRIServer it parses commands and keeps registry
// state (domains, contacts, the redemption and failed-domain lifecycles) on a virtual clock. Create it with
// NewSimServer. The behaviour is documentation-based, not OT&E-verified.
type SimServer struct {
	*Stateful
	addr  string
	admin *AdminServer
}

type simConfig struct {
	cfg        StatefulConfig
	seedFile   string
	admin      bool
	adminToken string
	tls        bool
	users      map[string]string
	mismatch   string
}

// SimOption configures NewSimServer. All options describe documentation-based behaviour, not OT&E-verified.
type SimOption func(*simConfig)

// WithSeedYAML loads the starting registry from in-memory seed YAML.
func WithSeedYAML(data []byte) SimOption { return func(c *simConfig) { c.cfg.SeedYAML = data } }

// WithSeedFile loads the starting registry from a seed YAML file; a read error fails NewSimServer.
func WithSeedFile(path string) SimOption { return func(c *simConfig) { c.seedFile = path } }

// WithClockStart sets the virtual clock start (default: now).
func WithClockStart(t time.Time) SimOption { return func(c *simConfig) { c.cfg.ClockStart = t } }

// WithRunningClock makes virtual time advance with real time instead of staying frozen.
func WithRunningClock() SimOption { return func(c *simConfig) { c.cfg.RunningClock = true } }

// WithUsers turns on strict login: map of RegAcc to plaintext password. The client must send the MD5 hex digest of
// the password, as DENIC requires. Without it any user logs in and becomes the RegAcc.
func WithUsers(users map[string]string) SimOption {
	return func(c *simConfig) {
		c.users = map[string]string{}
		for k, v := range users {
			c.users[k] = md5Hex(v)
		}
	}
}

// WithPreset applies a named behaviour set: "generic" or "denic-test" (redemption and failed window 24h, fixed
// AuthInfo2 code, test-platform INFO message). An unknown name fails NewSimServer.
func WithPreset(name string) SimOption { return func(c *simConfig) { c.cfg.Preset = name } }

// WithRedemption sets the redemption period; it wins over a preset.
func WithRedemption(d time.Duration) SimOption { return func(c *simConfig) { c.cfg.Redemption = d } }

// WithFailedWindow sets how long a failed domain stays before removal; it wins over a preset.
func WithFailedWindow(d time.Duration) SimOption {
	return func(c *simConfig) { c.cfg.FailedWindow = d }
}

// WithFailingNameservers makes domains using these name servers end up failed after CREATE.
func WithFailingNameservers(hosts ...string) SimOption {
	return func(c *simConfig) { c.cfg.FailingNameservers = append(c.cfg.FailingNameservers, hosts...) }
}

// WithFailingDomains makes CREATE of these domain names end up failed.
func WithFailingDomains(names ...string) SimOption {
	return func(c *simConfig) { c.cfg.FailingDomains = append(c.cfg.FailingDomains, names...) }
}

// WithFaultMismatch makes matching CHECK and INFO responses carry a different name ("domain:info", "domain:*", "*").
func WithFaultMismatch(selector string) SimOption {
	return func(c *simConfig) { c.mismatch = selector }
}

// WithFaultProfile applies a fault profile (login faults, delays, disconnects, malformed frames, split writes).
// WithFaultMismatch is applied on top, whatever the option order.
func WithFaultProfile(p fault.FaultProfile) SimOption {
	return func(c *simConfig) { c.cfg.FaultProfile = p }
}

// WithAdmin also serves the admin HTTP API on 127.0.0.1:0; see AdminURL. An empty token is allowed on loopback.
func WithAdmin(token string) SimOption {
	return func(c *simConfig) { c.admin, c.adminToken = true, token }
}

// WithTLS serves over TLS with a self-signed certificate (TLS 1.2 minimum) instead of plain TCP.
func WithTLS() SimOption { return func(c *simConfig) { c.tls = true } }

// WithMaxFrame sets the maximum inbound frame payload in bytes (default DefaultMaxFrame).
func WithMaxFrame(n int) SimOption { return func(c *simConfig) { c.cfg.MaxFrame = n } }

// WithLogger routes server log lines to f, for example t.Logf. By default the server logs nothing.
func WithLogger(f func(format string, args ...any)) SimOption {
	return func(c *simConfig) { c.cfg.Logf = f }
}

// WithRandSeed seeds the fault engine's reproducible delay ranges.
func WithRandSeed(seed uint64) SimOption { return func(c *simConfig) { c.cfg.RandSeed = seed } }

// NewSimServer starts a stateful RRI server on 127.0.0.1:0 and stops it with t.Cleanup. Any setup error fails the
// test with t.Fatal.
func NewSimServer(t testingT, opts ...SimOption) *SimServer {
	t.Helper()
	sc := &simConfig{}
	for _, o := range opts {
		o(sc)
	}
	if sc.cfg.Logf == nil {
		sc.cfg.Logf = func(string, ...any) {}
	}
	if sc.mismatch != "" {
		sc.cfg.FaultProfile.FaultMismatch = sc.mismatch
	}
	if sc.users != nil {
		sc.cfg.Users = sc.users
	}
	if sc.seedFile != "" {
		data, err := os.ReadFile(sc.seedFile)
		if err != nil {
			t.Fatal("NewSimServer: read seed file:", err)
			return nil
		}
		sc.cfg.SeedYAML = data
	}
	st, err := NewStateful(sc.cfg)
	if err != nil {
		t.Fatal("NewSimServer:", err)
		return nil
	}

	var ln net.Listener
	if sc.tls {
		cert, cerr := generateSelfSignedCert()
		if cerr != nil {
			t.Fatal("NewSimServer: generateSelfSignedCert:", cerr)
			return nil
		}
		ln, err = tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal("NewSimServer: listen:", err)
		return nil
	}
	s := &SimServer{Stateful: st, addr: ln.Addr().String()}
	if sc.admin {
		aln, aerr := net.Listen("tcp", "127.0.0.1:0")
		if aerr != nil {
			_ = ln.Close() //nolint:errcheck // aborting setup
			t.Fatal("NewSimServer: admin listen:", aerr)
			return nil
		}
		s.admin = st.ServeAdminListener(aln, sc.adminToken)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = st.Serve(ctx, ln) //nolint:errcheck // Serve returns nil on cancel; accept errors are logged
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		if s.admin != nil {
			sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer scancel()
			_ = s.admin.Shutdown(sctx) //nolint:errcheck // best-effort shutdown in Cleanup
		}
	})
	return s
}

// Addr returns the RRI listen address "127.0.0.1:PORT".
func (s *SimServer) Addr() string { return s.addr }

// AdminURL returns the admin API base URL ("http://127.0.0.1:PORT"), or "" when WithAdmin was not used.
func (s *SimServer) AdminURL() string {
	if s.admin == nil {
		return ""
	}
	return "http://" + s.admin.Addr()
}

// Advance moves the virtual clock forward by d and settles.
func (s *SimServer) Advance(d time.Duration) (time.Time, error) {
	return s.AdvanceBy(d.String())
}
