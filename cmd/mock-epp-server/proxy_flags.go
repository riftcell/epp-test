package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/proxy"
	"github.com/riftcell/epp-test/pkg/epp/record"
)

const (
	envUpstream         = "EPP_MOCK_UPSTREAM"
	envUpstreamCert     = "EPP_MOCK_UPSTREAM_CERT"
	envUpstreamKey      = "EPP_MOCK_UPSTREAM_KEY"
	envUpstreamCA       = "EPP_MOCK_UPSTREAM_CA"
	envAllowNonLoopback = "EPP_MOCK_ALLOW_NONLOOPBACK_PROXY"
)

// proxyFlags carries the proxy settings plus the simulator-only settings that conflict with proxy mode.
type proxyFlags struct {
	Upstream, Cert, Key, CA, Record, Addr string
	AllowNonLoopback                      bool
	// simulator-only settings that conflict with proxy mode
	Fixtures, Replay, Seed, Profile, ProfileFile, FaultProfile, FaultProfileYAML, SeedYAML, SplitWrites, AdminAddr, Mode string
	ReplayStrict, FaultFlagsSet                                                                                          bool
	// SimFlagsSet lists explicitly set simulator-only flags (names without dashes, simOnlyFlags order).
	SimFlagsSet []string
}

// simOnlyFlags is the inventory of simulator-only settings that proxy mode ignores. An explicit flag is a
// hard error with --upstream; the env var alone only logs a warning. Flag "" marks an env-only setting.
var simOnlyFlags = []struct{ Flag, Env string }{
	{"max-sessions", envMaxSessions},
	{"max-objects", envMaxObjects},
	{"max-queue", envMaxQueue},
	{"max-check-names", envMaxCheckNames},
	{"max-ds-records", envMaxDSRecords},
	{"auth", envAuth},
	{"auth-file", envAuthFile},
	{"strict-services", envStrictServices},
	{"state-scope", envStateScope},
	{"clock-start", envClockStart},
	{"clock", envClock},
	{"rand-seed", envRandSeed},
	{"delete-grace", envDeleteGrace},
	{"rgp", envRGP},
	{"rgp-redemption", envRGPRedemption},
	{"rgp-pending-delete", envRGPPendingDelete},
	{"rgp-pending-restore", envRGPPendingRestore},
	{"transfer-window", envTransferWindow},
	{"poll-piggyback", envPollPiggyback},
	{"admin-token", envAdminToken},
	{"tls-cert", envTLSCert},
	{"tls-key", envTLSKey},
	{"ca-file", envCAFile},
	{"mode", ""}, // only "mode stateful" lands here; stateless is rejected via proxyFlags.Mode
	{"", envAuthUsers},
}

// simFlagsSet returns the explicitly set simulator-only flag names in simOnlyFlags order.
func simFlagsSet(explicit map[string]bool) []string {
	var out []string
	for _, e := range simOnlyFlags {
		if e.Flag != "" && explicit[e.Flag] {
			out = append(out, e.Flag)
		}
	}
	return out
}

// proxyEnvWarnings returns one warning per simulator-only env var that is set while its flag is not explicit.
func proxyEnvWarnings(getenv func(string) string, explicit map[string]bool) []string {
	var out []string
	for _, e := range simOnlyFlags {
		if e.Env == "" || explicit[e.Flag] || getenv(e.Env) == "" {
			continue
		}
		out = append(out, fmt.Sprintf("%s is set but ignored in proxy mode (--upstream does not run the simulator)", e.Env))
	}
	return out
}

// validateProxy reports every proxy-mode problem at once (Phase 12 report-all convention); nil when Upstream is "".
func validateProxy(f proxyFlags) error {
	if f.Upstream == "" {
		return nil
	}
	var errs []error
	if f.Record == "" {
		errs = append(errs, errors.New("--upstream needs --record"))
	}
	if _, _, err := proxy.ParseUpstream(f.Upstream); err != nil {
		errs = append(errs, err)
	}
	if err := proxy.CheckBind(f.Addr, f.AllowNonLoopback); err != nil {
		errs = append(errs, err)
	}
	if (f.Cert == "") != (f.Key == "") {
		errs = append(errs, errors.New("--upstream-cert and --upstream-key must be set together"))
	}
	conflict := func(set bool, name string) {
		if set {
			errs = append(errs, fmt.Errorf("--upstream cannot be combined with --%s (the proxy does not run the simulator)", name))
		}
	}
	conflict(f.Fixtures != "", "fixtures")
	conflict(f.Replay != "", "replay")
	conflict(f.ReplayStrict, "replay-strict")
	conflict(f.Seed != "", "seed")
	conflict(f.Profile != "" && f.Profile != "generic", "profile")
	conflict(f.ProfileFile != "", "profile-file")
	conflict(f.FaultProfile != "", "fault-profile")
	conflict(f.FaultProfileYAML != "", "fault-profile-yaml")
	conflict(f.SeedYAML != "", "seed-yaml")
	conflict(f.SplitWrites != "", "split-writes")
	conflict(f.FaultFlagsSet, "fault flags (--connect-delay, --login-mode, --login-fail-count, --response-delay, --disconnect-after, --malformed-frame, --fault-mismatch, --split-writes)")
	conflict(f.AdminAddr != "", "admin-addr")
	conflict(f.Mode == "stateless", "mode stateless")
	for _, n := range f.SimFlagsSet {
		conflict(true, n)
	}
	return errors.Join(errs...)
}

// proxyBanner returns the startup line; it never includes file paths or contents (D-20).
func proxyBanner(upstream string, haveCert, haveCA bool) string {
	cc, ca := "none", "system"
	if haveCert {
		cc = "set"
	}
	if haveCA {
		ca = "custom"
	}
	return fmt.Sprintf("proxy upstream=%s (verified TLS, client-cert=%s, ca=%s)", upstream, cc, ca)
}

// runProxy builds the upstream TLS config, the proxy and serves ln until ctx is done.
func runProxy(ctx context.Context, ln net.Listener, f proxyFlags, rec *record.Writer, maxFrame int, idle time.Duration) (proxy.Stats, error) {
	host, _, err := proxy.ParseUpstream(f.Upstream)
	if err != nil {
		return proxy.Stats{}, fmt.Errorf("proxy: %w", err)
	}
	tc, err := proxy.BuildUpstreamTLS(host, f.Cert, f.Key, f.CA)
	if err != nil {
		return proxy.Stats{}, fmt.Errorf("proxy: %w", err)
	}
	p, err := proxy.New(proxy.Config{Upstream: f.Upstream, UpstreamTLS: tc, Recorder: rec, MaxFrame: maxFrame, IdleTimeout: idle})
	if err != nil {
		return proxy.Stats{}, fmt.Errorf("proxy: %w", err)
	}
	serr := p.Serve(ctx, ln)
	return p.Stats(), serr
}

// proxyMain runs the recording proxy instead of the simulator (D-19). The local side terminates TLS with the
// mock's self-signed certificate exactly like the simulator.
func proxyMain(pf proxyFlags, redact, san string, maxFrame int, idle time.Duration) {
	cert, err := genSelfSignedCert(splitSANs(san))
	if err != nil {
		log.Fatalf("mock-epp-server: generate cert: %v", err)
	}
	ln, err := tls.Listen("tcp", pf.Addr, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		log.Fatalf("mock-epp-server: listen %s: %v", pf.Addr, err)
	}
	rw, finish, err := openProxyRecorder(pf.Record, redact, time.Now(), os.Stderr)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	defer ln.Close() //nolint:errcheck // best-effort close in defer; server shutdown

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("mock-epp-server listening on %s (TLS, no client auth)", pf.Addr)
	log.Printf("mock-epp-server: %s", proxyBanner(pf.Upstream, pf.Cert != "", pf.CA != ""))
	log.Printf("mock-epp-server: record=%s (proxy, redact=%s)", pf.Record, redact)

	st, err := runProxy(ctx, ln, pf, rw, maxFrame, idle)
	if err != nil {
		log.Printf("mock-epp-server: proxy: %v", err)
	}
	log.Printf("mock-epp-server: proxy: %d sessions, %d login passthrough, %d recorded, %d unrecorded", st.Sessions, st.LoginPassthrough, st.Relayed, st.Unrecorded)
	line, ferr := finish()
	if ferr != nil {
		log.Printf("mock-epp-server: %v", ferr)
	}
	log.Printf("mock-epp-server: %s", line)
}
