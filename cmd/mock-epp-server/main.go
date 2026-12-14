// Command mock-epp-server is a standalone EPP TLS mock server for manual integration testing.
//
// It listens on 127.0.0.1:7700 by default, accepts any TLS client (no client-cert
// requirement) and sends an EPP greeting on connect. By default it is stateful: a
// session state machine answers 2002 before login, 1500 on logout and RFC 5730 result
// codes for protocol errors. Use -mode stateless for the v1.2.2 behaviour: commands are
// recognised by namespace URI (any prefix or the default namespace), domain:check
// returns all names as available, and everything else succeeds with 1000. Frames with a
// DOCTYPE, a processing instruction or nesting deeper than 64 get 2001. Ctrl+C / SIGTERM
// triggers a graceful shutdown.
//
// Session and auth (flag, overriding the environment variable, overriding the default):
//
//	-mode              EPP_MOCK_MODE              stateful (default) or stateless
//	-auth              EPP_MOCK_AUTH              any (default) or strict
//	-auth-file         EPP_MOCK_AUTH_FILE         YAML users file for -auth strict
//	(no flag)          EPP_MOCK_AUTH_USERS        "id:pw,id2:pw2" users for -auth strict
//	-strict-services   EPP_MOCK_STRICT_SERVICES   reject undeclared services (true|false)
//	-version           (no env)                   print "mock-epp-server <version>" and exit (set at build time with -ldflags -X main.version)
//	-profile           EPP_MOCK_PROFILE           registry profile: generic (default), nicat, internetx, eurid
//
// Registry state (flag, overriding the environment variable, overriding the default):
//
//	-state-scope       EPP_MOCK_STATE_SCOPE       global (default), registrar or connection
//	-clock-start       EPP_MOCK_CLOCK_START       RFC 3339 virtual clock start (default: startup time)
//	-clock             EPP_MOCK_CLOCK             frozen (default) or running virtual clock
//	-rand-seed         EPP_MOCK_RAND_SEED         PRNG seed (default: random, logged)
//	-delete-grace      EPP_MOCK_DELETE_GRACE      pendingDelete duration before purge (default 0 = immediate)
//	-rgp               EPP_MOCK_RGP               enable the RFC 3915 redemption grace period (true|false)
//	-rgp-redemption    EPP_MOCK_RGP_REDEMPTION    redemptionPeriod length (default 720h)
//	-rgp-pending-delete EPP_MOCK_RGP_PENDING_DELETE pendingDelete length after redemption (default 120h)
//	-rgp-pending-restore EPP_MOCK_RGP_PENDING_RESTORE window for the restore report (default 168h)
//	-transfer-window   EPP_MOCK_TRANSFER_WINDOW   auto-approve pending transfers after this long (default 15s, 0 disables)
//	-poll-piggyback    EPP_MOCK_POLL_PIGGYBACK    add msgQ to every logged-in response (true|false)
//	-seed              EPP_MOCK_SEED              YAML seed file loaded at startup and restored by reset
//	-fixtures          EPP_MOCK_FIXTURES          YAML response fixtures (fault -> fixture -> replay -> profile -> core)
//	-replay            EPP_MOCK_REPLAY            recording replayed as response fixtures after -fixtures
//	-replay-strict     EPP_MOCK_REPLAY_STRICT     unmatched commands get 2400 instead of falling through (needs -replay)
//	-record            EPP_MOCK_RECORD            write a redacted 0600 recording of every exchange this mock serves (self-tap)
//	-redact            EPP_MOCK_REDACT            redaction level for -record: strict (default), names or none
//	-admin-addr        EPP_MOCK_ADMIN_ADDR        opt-in HTTP admin listener (default: none)
//	-admin-token       EPP_MOCK_ADMIN_TOKEN       bearer token for the admin listener (required off loopback)
//
// Named registry profiles are modelled on public registry documentation: documentation-based,
// not OT&E-verified. They need -mode stateful (exit 2 otherwise). -profile (registry behaviour)
// is unrelated to -fault-profile (fault injection). A profile may change defaults of other
// settings (nicat: immediate transfer; eurid: 40-day authInfo validity); an explicit flag or
// env var wins (built-in default < profile < env < explicit flag).
//
// Resource limits (flag, overriding the environment variable, overriding the default):
//
//	-idle-timeout      EPP_MOCK_IDLE_TIMEOUT      close after no complete frame (default 5m, 0 disables)
//	-max-sessions      EPP_MOCK_MAX_SESSIONS      concurrent connections (default 256)
//	-max-objects       EPP_MOCK_MAX_OBJECTS       stored objects (default 100000)
//	-max-queue         EPP_MOCK_MAX_QUEUE         messages per poll queue (default 10000)
//	-max-check-names   EPP_MOCK_MAX_CHECK_NAMES   names per check, more get 2306 (default 100)
//	-max-ds-records    EPP_MOCK_MAX_DS_RECORDS    secDNS DS records per domain, more get 2306 (default 8)
//
// Recording proxy (needs -record; conflicts with the simulator flags):
//
//	-upstream          EPP_MOCK_UPSTREAM          fixed host:port to proxy to (verified TLS)
//	-upstream-cert     EPP_MOCK_UPSTREAM_CERT     PEM client certificate file for upstream mTLS
//	-upstream-key      EPP_MOCK_UPSTREAM_KEY      PEM client key file for upstream mTLS
//	-upstream-ca       EPP_MOCK_UPSTREAM_CA       PEM CA bundle for the upstream (default: system roots)
//	-allow-nonloopback-proxy EPP_MOCK_ALLOW_NONLOOPBACK_PROXY  allow a non-loopback listen address
//
// Subcommands:
//
//	mock-epp-server fixtures lint <file>   validate a fixture file (exit 0 valid, 1 errors, 2 usage)
//	mock-epp-server recording import [--format auto|frames|xml] [--redact strict|names|none] -o <out.yaml> <in|->
//	mock-epp-server recording lint <file>  fail on unredacted secrets or personal data in a recording
//
// Usage:
//
//	go run ./cmd/mock-epp-server
//	go run ./cmd/mock-epp-server -addr 0.0.0.0:7700
//	go run ./cmd/mock-epp-server -addr 0.0.0.0:7700 -san mock-epp
//
// The default listen address can also be set with the EPP_MOCK_ADDR environment
// variable (the Docker image sets it to 0.0.0.0:7700); -addr overrides it.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"math/big"
	"net"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	simseed "github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/epp/record"
	"github.com/riftcell/epp-test/pkg/fault"
)

// version is the build version, set with -ldflags "-X main.version=<v>" (Makefile and Dockerfile pass it).
var version = "dev"

// wantsVersion reports whether args request --version (-version, --version, -version=true, --version=true) before any "--" terminator.
func wantsVersion(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "-version", "--version", "-version=true", "--version=true":
			return true
		}
	}
	return false
}

// defaultTransferWindow is the CLI default auto-approval window (D-03).
const defaultTransferWindow = 15 * time.Second

const (
	envAddr      = "EPP_MOCK_ADDR"
	fallbackAddr = "127.0.0.1:7700"

	envMaxFrame      = "EPP_MOCK_MAX_FRAME"
	envIdleTimeout   = "EPP_MOCK_IDLE_TIMEOUT"
	envMaxSessions   = "EPP_MOCK_MAX_SESSIONS"
	envMaxObjects    = "EPP_MOCK_MAX_OBJECTS"
	envMaxQueue      = "EPP_MOCK_MAX_QUEUE"
	envMaxCheckNames = "EPP_MOCK_MAX_CHECK_NAMES"
	envMaxDSRecords  = "EPP_MOCK_MAX_DS_RECORDS"

	envRGP               = "EPP_MOCK_RGP"
	envRGPRedemption     = "EPP_MOCK_RGP_REDEMPTION"
	envRGPPendingDelete  = "EPP_MOCK_RGP_PENDING_DELETE"
	envRGPPendingRestore = "EPP_MOCK_RGP_PENDING_RESTORE"

	envMode           = "EPP_MOCK_MODE"
	envAuth           = "EPP_MOCK_AUTH"
	envAuthFile       = "EPP_MOCK_AUTH_FILE"
	envAuthUsers      = "EPP_MOCK_AUTH_USERS"
	envStrictServices = "EPP_MOCK_STRICT_SERVICES"
	envStateScope     = "EPP_MOCK_STATE_SCOPE"
	envClockStart     = "EPP_MOCK_CLOCK_START"
	envRandSeed       = "EPP_MOCK_RAND_SEED"
	envDeleteGrace    = "EPP_MOCK_DELETE_GRACE"
	envClock          = "EPP_MOCK_CLOCK"
	envTransferWindow = "EPP_MOCK_TRANSFER_WINDOW"
	envPollPiggyback  = "EPP_MOCK_POLL_PIGGYBACK"
	envSeed           = "EPP_MOCK_SEED"
	envFixtures       = "EPP_MOCK_FIXTURES"
	envProfile        = "EPP_MOCK_PROFILE"
	envAdminAddr      = "EPP_MOCK_ADMIN_ADDR"
	envAdminToken     = "EPP_MOCK_ADMIN_TOKEN" //nolint:gosec // env var name, not a credential
)

// envString returns the trimmed value of key, or fallback when unset or blank.
func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// envBool returns the boolean in key, or fallback when unset or blank.
func envBool(key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("invalid %s=%q: must be true or false", key, v)
	}
	return b, nil
}

// buildAuthConfig assembles the auth configuration. Returned warnings never contain passwords.
func buildAuthConfig(authMode, authFile, envUsers string) (eppsim.AuthConfig, []string, error) {
	strict, err := eppsim.ParseAuthMode(authMode)
	if err != nil {
		return eppsim.AuthConfig{}, nil, fmt.Errorf("--auth: %w", err)
	}
	var warnings []string
	if authFile != "" && !strict {
		return eppsim.AuthConfig{}, nil, errors.New("--auth-file requires --auth strict")
	}
	if !strict {
		if envUsers != "" {
			warnings = append(warnings, envAuthUsers+" is ignored unless --auth strict")
		}
		return eppsim.AuthConfig{}, warnings, nil
	}
	envMap, err := eppsim.ParseAuthUsers(envAuthUsers, envUsers)
	if err != nil {
		return eppsim.AuthConfig{}, nil, fmt.Errorf("%s: %w", envAuthUsers, err)
	}
	var fileMap map[string]string
	if authFile != "" {
		if fileMap, err = eppsim.LoadAuthFile(authFile); err != nil {
			return eppsim.AuthConfig{}, nil, fmt.Errorf("--auth-file: %w", err)
		}
	}
	cfg := eppsim.AuthConfig{Strict: true, Users: eppsim.MergeAuthUsers(envMap, fileMap)}
	if err := cfg.Validate(); err != nil {
		return eppsim.AuthConfig{}, nil, err //nolint:wrapcheck // Validate error is self-describing
	}
	return cfg, warnings, nil
}

// parseClockStart resolves the virtual clock start (D-07). "" means now, truncated to the second.
func parseClockStart(v string, now time.Time) (start time.Time, explicit bool, err error) {
	if v == "" {
		return now.UTC().Truncate(time.Second), false, nil
	}
	t, perr := time.Parse(time.RFC3339, v)
	if perr != nil {
		return time.Time{}, false, fmt.Errorf("invalid --clock-start/%s=%q: must be RFC 3339 such as 2026-01-15T10:00:00Z", envClockStart, v)
	}
	return t.UTC(), true, nil
}

// parseRandSeed resolves the PRNG seed (D-09). "" means a fresh random seed from crypto/rand, which the caller logs.
func parseRandSeed(v string) (seed uint64, explicit bool, err error) {
	if v == "" {
		var b [8]byte
		if _, rerr := rand.Read(b[:]); rerr != nil {
			return 0, false, fmt.Errorf("generate random seed: %w", rerr)
		}
		return binary.BigEndian.Uint64(b[:]), false, nil
	}
	n, perr := strconv.ParseUint(v, 10, 64)
	if perr != nil {
		return 0, false, fmt.Errorf("invalid --rand-seed/%s=%q: must be an unsigned 64-bit integer", envRandSeed, v)
	}
	return n, true, nil
}

// transferWindowExplicit reports whether the transfer window was set by flag or env,
// so a profile default does not override it.
func transferWindowExplicit() bool {
	if strings.TrimSpace(os.Getenv(envTransferWindow)) != "" {
		return true
	}
	set := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "transfer-window" {
			set = true
		}
	})
	return set
}

// profileBanner is the registry-profile startup log line payload.
func profileBanner(i profile.Info) string {
	if i.Name == "generic" {
		return "profile=generic (RFC baseline)"
	}
	return fmt.Sprintf("profile=%s (%s; %d guess rules active)", i.Name, i.Provenance, i.GuessRules)
}

// modeBanner is the second startup log line payload.
func modeBanner(m eppsim.Mode, explicit bool) string {
	if m == eppsim.ModeStateful && !explicit {
		return "mode=stateful (default since v1.3; use --mode=stateless for legacy behaviour)"
	}
	return "mode=" + string(m)
}

// defaultMaxFrame returns the frame payload limit from envKey, or fallback when
// the variable is unset or blank. An invalid value is an error rather than a
// silent fallback: a misconfigured limit should fail fast, not run unbounded.
func defaultMaxFrame(envKey string, fallback int) (int, error) {
	return envInt(envKey, fallback)
}

// envInt returns the integer in envKey (1..MaxInt32), or fallback when unset or blank.
func envInt(envKey string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(envKey))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > math.MaxInt32 {
		return 0, fmt.Errorf("invalid %s=%q: must be an integer between 1 and %d", envKey, v, math.MaxInt32)
	}
	return n, nil
}

// envDuration returns the duration in envKey, or fallback when unset or blank. 0 is valid
// (it disables the idle timeout); negative or unparsable values are errors.
func envDuration(envKey string, fallback time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(envKey))
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid %s=%q: must be a duration >= 0 such as 5m or 30s (0 disables)", envKey, v)
	}
	return d, nil
}

// defaultListenAddr returns the trimmed value of envKey when set and non-empty,
// otherwise fallback. The env var only sets the -addr flag default, so an explicit
// -addr still wins. The Docker image sets it to 0.0.0.0 so that passing only fault
// flags does not silently bind container loopback.
func defaultListenAddr(envKey, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		return v
	}
	return fallback
}

// loadFaultProfile loads a YAML fault profile from profilePath (if non-empty),
// then applies any CLI flags that were explicitly set on the command line.
//
// CRITICAL: Use flag.Visit (not flag.VisitAll). flag.Visit calls the function only
// for flags that were explicitly provided on the command line. flag.VisitAll also
// visits flags with default values, which would incorrectly override YAML settings
// with empty strings when the flag was not set (RESEARCH.md Pitfall 3).
func loadFaultProfile(
	profilePath,
	connectDelay, loginMode string,
	loginFailCount int,
	responseDelay string,
	disconnectAfter int,
	malformedFrame, faultMismatch string,
) (fault.FaultProfile, error) {
	faultProf, err := fault.LoadProfile(profilePath)
	if err != nil {
		return fault.FaultProfile{}, fmt.Errorf("load fault faultProf: %w", err)
	}

	// Override YAML with any CLI flags that were explicitly set.
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "connect-delay":
			faultProf.ConnectDelay = connectDelay
		case "login-mode":
			faultProf.LoginMode = loginMode
		case "login-fail-count":
			faultProf.LoginFailCount = loginFailCount
		case "response-delay":
			faultProf.ResponseDelay = responseDelay
		case "disconnect-after":
			faultProf.DisconnectAfter = disconnectAfter
		case "malformed-frame":
			faultProf.MalformedFrame = malformedFrame
		case "fault-mismatch":
			faultProf.FaultMismatch = faultMismatch
		}
	})

	// ParseDurations is called here (after overrides) not in LoadProfile.
	// This is the single call that resolves all duration strings to time.Duration.
	return faultProf, faultProf.ParseDurations() //nolint:wrapcheck // pkg/fault error is self-describing; wrapping adds no context
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "fixtures" {
		os.Exit(runFixtures(os.Args[2:], os.Stdout, os.Stderr)) // D-15: before any flag/env parsing
	}
	if len(os.Args) > 1 && os.Args[1] == "recording" {
		os.Exit(runRecording(os.Args[2:], os.Stdin, os.Stdout, os.Stderr)) // Phase 16: before any flag/env parsing
	}
	if wantsVersion(os.Args[1:]) {
		fmt.Println("mock-epp-server " + version)
		os.Exit(0)
	}
	envLimit, err := defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	def := eppsim.DefaultLimits()
	envIdle, err := envDuration(envIdleTimeout, def.IdleTimeout)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envGrace, err := envDuration(envDeleteGrace, 0)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envRGPOn, err := envBool(envRGP, false)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envRGPRed, err := envDuration(envRGPRedemption, eppsim.DefaultRGPRedemption)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envRGPPD, err := envDuration(envRGPPendingDelete, eppsim.DefaultRGPPendingDelete)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envRGPPR, err := envDuration(envRGPPendingRestore, eppsim.DefaultRGPPendingRestore)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envWindow, err := envDuration(envTransferWindow, defaultTransferWindow)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envPiggy, err := envBool(envPollPiggyback, false)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envInts := map[string]*int{
		envMaxSessions:   new(int),
		envMaxObjects:    new(int),
		envMaxQueue:      new(int),
		envMaxCheckNames: new(int),
		envMaxDSRecords:  new(int),
	}
	for k, fb := range map[string]int{
		envMaxSessions:   def.MaxSessions,
		envMaxObjects:    def.MaxObjects,
		envMaxQueue:      def.MaxQueue,
		envMaxCheckNames: def.MaxCheckNames,
		envMaxDSRecords:  def.MaxDSRecords,
	} {
		if *envInts[k], err = envInt(k, fb); err != nil {
			log.Fatalf("mock-epp-server: %v", err)
		}
	}
	envStrict, err := envBool(envStrictServices, false)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	envRStrict, err := envBool(envReplayStrict, false)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	addr := flag.String("addr", defaultListenAddr(envAddr, fallbackAddr), "TCP address to listen on (host:port); default from $EPP_MOCK_ADDR, else 127.0.0.1:7700")
	faultProfile := flag.String("fault-profile", "", "path to YAML fault profile for fault injection (flags override YAML values); not the registry --profile")
	connectDelay := flag.String("connect-delay", "", "sleep before TLS greeting (e.g. 2s, 500ms) [D-05]")
	loginMode := flag.String("login-mode", "", "login fault: always|flap|hang|disconnect [D-03]")
	loginFailCount := flag.Int("login-fail-count", 0, "login failures before allow in flap mode [D-03]")
	responseDelay := flag.String("response-delay", "", "global response delay (e.g. 100ms) [D-06]")
	disconnectAfter := flag.Int("disconnect-after", 0, "close after N operations, 0=disabled [D-04]")
	malformedFrame := flag.String("malformed-frame", "", "length_overflow|invalid_xml|garbage [D-07]")
	faultMismatch := flag.String("fault-mismatch", "", "op substring for mismatch response (e.g. domain:create) [D-08]")
	maxFrame := flag.Int("max-frame", envLimit, "maximum frame payload in bytes; larger frames are logged and the connection closed; default from $EPP_MOCK_MAX_FRAME, else 1048576")
	idleTimeout := flag.Duration("idle-timeout", envIdle, "close a connection after this long without a complete frame; 0 disables; default from $EPP_MOCK_IDLE_TIMEOUT, else 5m")
	maxSessions := flag.Int("max-sessions", *envInts[envMaxSessions], "maximum concurrent connections; extra connections are logged and closed before the greeting; default from $EPP_MOCK_MAX_SESSIONS, else 256")
	maxObjects := flag.Int("max-objects", *envInts[envMaxObjects], "maximum stored objects per registry (domains + contacts + hosts); more get 2400; default from $EPP_MOCK_MAX_OBJECTS, else 100000")
	maxQueue := flag.Int("max-queue", *envInts[envMaxQueue], "maximum messages per registrar poll queue; new messages are dropped and logged when full; default from $EPP_MOCK_MAX_QUEUE, else 10000")
	maxCheckNames := flag.Int("max-check-names", *envInts[envMaxCheckNames], "maximum names per check command; more get result 2306; default from $EPP_MOCK_MAX_CHECK_NAMES, else 100")
	maxDSRecords := flag.Int("max-ds-records", *envInts[envMaxDSRecords], "maximum secDNS DS records per domain; more get result 2306; default from $EPP_MOCK_MAX_DS_RECORDS, else 8")
	mode := flag.String("mode", envString(envMode, string(eppsim.ModeStateful)), "stateful|stateless; stateless restores v1.2.2 always-succeeds behaviour; default from $EPP_MOCK_MODE, else stateful")
	authMode := flag.String("auth", envString(envAuth, "any"), "any|strict; strict accepts only configured clID/password pairs (2200 otherwise); default from $EPP_MOCK_AUTH, else any")
	authFile := flag.String("auth-file", envString(envAuthFile, ""), "YAML file of users (users: [{id, password}]) for -auth strict; default from $EPP_MOCK_AUTH_FILE")
	strictServices := flag.Bool("strict-services", envStrict, "reject undeclared object (2307) and extension (2103) namespaces; default from $EPP_MOCK_STRICT_SERVICES, else false")
	stateScope := flag.String("state-scope", envString(envStateScope, string(eppsim.ScopeGlobal)), "global|registrar|connection; registry sharing across connections; default from $EPP_MOCK_STATE_SCOPE, else global")
	clockStart := flag.String("clock-start", envString(envClockStart, ""), "RFC 3339 start of the virtual clock (frozen or running), e.g. 2026-01-15T10:00:00Z; default from $EPP_MOCK_CLOCK_START, else real time at startup")
	randSeed := flag.String("rand-seed", envString(envRandSeed, ""), "unsigned integer seed for generated authInfo; default from $EPP_MOCK_RAND_SEED, else random (logged)")
	deleteGrace := flag.Duration("delete-grace", envGrace, "keep deleted domains in pendingDelete for this long on the virtual clock (delete answers 1001); 0 deletes immediately; default from $EPP_MOCK_DELETE_GRACE, else 0")
	rgp := flag.Bool("rgp", envRGPOn, "enable the RFC 3915 redemption grace period: delete answers 1001 and the domain enters redemptionPeriod, restorable with rgp:restore; wins over --delete-grace; default from $EPP_MOCK_RGP, else false")
	rgpRedemption := flag.Duration("rgp-redemption", envRGPRed, "RGP redemptionPeriod length on the virtual clock; default from $EPP_MOCK_RGP_REDEMPTION, else 720h (30 days)")
	rgpPendingDelete := flag.Duration("rgp-pending-delete", envRGPPD, "RGP pendingDelete length after the redemptionPeriod; default from $EPP_MOCK_RGP_PENDING_DELETE, else 120h (5 days)")
	rgpPendingRestore := flag.Duration("rgp-pending-restore", envRGPPR, "window for the restore report after a restore request; default from $EPP_MOCK_RGP_PENDING_RESTORE, else 168h (7 days)")
	clockMode := flag.String("clock", envString(envClock, string(eppsim.ClockFrozen)), "frozen|running; running makes the virtual clock follow real time from --clock-start; default from $EPP_MOCK_CLOCK, else frozen")
	transferWindow := flag.Duration("transfer-window", envWindow, "auto-approve pending domain transfers after this long on the virtual clock; 0 disables; default from $EPP_MOCK_TRANSFER_WINDOW, else 15s")
	pollPiggyback := flag.Bool("poll-piggyback", envPiggy, "add <msgQ count id/> to every logged-in response while the poll queue is non-empty; default from $EPP_MOCK_POLL_PIGGYBACK, else false")
	seedPath := flag.String("seed", envString(envSeed, ""), "YAML seed file loaded into the registry at startup and restored by reset; default from $EPP_MOCK_SEED")
	adminAddr := flag.String("admin-addr", envString(envAdminAddr, ""), "opt-in HTTP admin listener (host:port), e.g. 127.0.0.1:8700; unset = no listener; non-loopback needs --admin-token; default from $EPP_MOCK_ADMIN_ADDR")
	adminToken := flag.String("admin-token", envString(envAdminToken, ""), "bearer token for the admin listener (prefer $EPP_MOCK_ADMIN_TOKEN: flags are visible in process lists)")
	san := flag.String("san", "", "comma-separated extra cert SANs (hostnames or IPs), e.g. a Docker Compose service name")
	regProfile := flag.String("profile", envString(envProfile, "generic"), "registry profile: generic|nicat|internetx|eurid; named profiles are modelled on public registry documentation ("+profile.Provenance+") and need --mode=stateful; not the same as -fault-profile (fault injection); default from $EPP_MOCK_PROFILE, else generic")
	fixturesPath := flag.String("fixtures", envString(envFixtures, ""), "YAML response fixture file layered ahead of the stateful core (fault -> fixture -> replay -> profile -> core); validate with 'mock-epp-server fixtures lint <file>'; default from $EPP_MOCK_FIXTURES")
	replayPath := flag.String("replay", envString(envReplay, ""), "Phase 16 recording to replay as response fixtures after --fixtures (fault -> fixtures -> replay -> profile -> core); create one with 'mock-epp-server recording import'; default from $EPP_MOCK_REPLAY")
	replayStrict := flag.Bool("replay-strict", envRStrict, "answer commands with no (or no more) recorded response with 2400 instead of falling through; needs --replay; default from $EPP_MOCK_REPLAY_STRICT, else false")
	envAllowNL, err := envBool(envAllowNonLoopback, false)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	recordPath := flag.String("record", envString(envRecord, ""), "write a redacted recording (0600, must not exist) of every exchange this mock serves (self-tap); with --upstream it records the proxy session instead; default from $EPP_MOCK_RECORD")
	redactLevel := flag.String("redact", envString(envRedact, "strict"), "redaction level for --record: strict|names|none; none stores credentials and personal data unredacted; default from $EPP_MOCK_REDACT, else strict")
	upstream := flag.String("upstream", envString(envUpstream, ""), "run as a recording proxy to this fixed host:port (verified TLS); needs --record; binds to loopback unless --allow-nonloopback-proxy; default from $EPP_MOCK_UPSTREAM")
	upstreamCert := flag.String("upstream-cert", envString(envUpstreamCert, ""), "PEM client certificate file for upstream mutual TLS (mount it; never bake it into an image); default from $EPP_MOCK_UPSTREAM_CERT")
	upstreamKey := flag.String("upstream-key", envString(envUpstreamKey, ""), "PEM client key file for upstream mutual TLS (mount it; never bake it into an image); default from $EPP_MOCK_UPSTREAM_KEY")
	upstreamCA := flag.String("upstream-ca", envString(envUpstreamCA, ""), "PEM CA bundle for verifying the upstream; default from $EPP_MOCK_UPSTREAM_CA, else system roots")
	allowNonLoopback := flag.Bool("allow-nonloopback-proxy", envAllowNL, "allow the recording proxy to listen on a non-loopback address (needed in Docker); default from $EPP_MOCK_ALLOW_NONLOOPBACK_PROXY, else false")
	_ = flag.Bool("version", false, "print the version (mock-epp-server <version>) and exit")
	flag.Parse()

	faultFlagsSet := false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "connect-delay", "login-mode", "login-fail-count", "response-delay", "disconnect-after", "malformed-frame", "fault-mismatch":
			faultFlagsSet = true
		}
	})
	pf := proxyFlags{
		Upstream: *upstream, Cert: *upstreamCert, Key: *upstreamKey, CA: *upstreamCA, Record: *recordPath, Addr: *addr,
		AllowNonLoopback: *allowNonLoopback, Fixtures: *fixturesPath, Replay: *replayPath, Seed: *seedPath, Profile: *regProfile,
		FaultProfile: *faultProfile, AdminAddr: *adminAddr, Mode: *mode, ReplayStrict: *replayStrict, FaultFlagsSet: faultFlagsSet,
	}
	if err := validateProxy(pf); err != nil {
		fmt.Fprintf(os.Stderr, "mock-epp-server: %s\n", strings.ReplaceAll(err.Error(), "\n", "\nmock-epp-server: "))
		os.Exit(2)
	}

	if _, err := record.ParseLevel(*redactLevel); err != nil {
		fmt.Fprintf(os.Stderr, "mock-epp-server: --redact: %v\n", err)
		os.Exit(2)
	}
	if *recordPath == "" {
		redactSet := false
		flag.Visit(func(f *flag.Flag) { redactSet = redactSet || f.Name == "redact" })
		if _, ok := os.LookupEnv(envRedact); ok {
			redactSet = true
		}
		if redactSet {
			log.Printf("mock-epp-server: warning: --redact is ignored without --record")
		}
	}

	if *replayStrict && *replayPath == "" {
		fmt.Fprintln(os.Stderr, "mock-epp-server: --replay-strict needs --replay")
		os.Exit(2)
	}

	if *maxFrame < 1 {
		log.Fatalf("mock-epp-server: -max-frame must be >= 1, got %d", *maxFrame)
	}

	if *upstream != "" {
		proxyMain(pf, *redactLevel, *san, *maxFrame, *idleTimeout)
		return
	}

	limits := eppsim.Limits{
		IdleTimeout:   *idleTimeout,
		MaxSessions:   *maxSessions,
		MaxObjects:    *maxObjects,
		MaxQueue:      *maxQueue,
		MaxCheckNames: *maxCheckNames,
		MaxDSRecords:  *maxDSRecords,
	}
	if err := limits.Validate(); err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}

	if *adminAddr != "" {
		if err := admin.ValidateBind(*adminAddr, *adminToken); err != nil {
			log.Fatalf("mock-epp-server: %v", err)
		}
		if *adminAddr == *addr {
			log.Fatalf("mock-epp-server: --admin-addr must differ from --addr")
		}
	} else if *adminToken != "" {
		log.Printf("mock-epp-server: warning: --admin-token is set but --admin-addr is not; no admin listener")
	}

	m, err := eppsim.ParseMode(*mode)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	if _, err := eppsim.CheckProfile(*regProfile, m); err != nil {
		fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", err)
		os.Exit(2) // D-08: startup error, usage-class exit code
	}
	explicit := strings.TrimSpace(os.Getenv(envMode)) != ""
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "mode" {
			explicit = true
		}
	})
	auth, warnings, err := buildAuthConfig(*authMode, *authFile, os.Getenv(envAuthUsers))
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	for _, w := range warnings {
		log.Printf("mock-epp-server: warning: %s", w)
	}
	if m == eppsim.ModeStateless && (auth.Strict || *strictServices) {
		log.Printf("mock-epp-server: warning: --auth and --strict-services are ignored in stateless mode")
	}

	scope, err := eppsim.ParseStateScope(*stateScope)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	cm, err := eppsim.ParseClockMode(*clockMode)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	if *transferWindow < 0 {
		log.Fatalf("mock-epp-server: invalid --transfer-window=%s: must be >= 0", *transferWindow)
	}
	if *deleteGrace < 0 {
		log.Fatalf("mock-epp-server: invalid --delete-grace=%s: must be >= 0", *deleteGrace)
	}
	for _, p := range []struct {
		name string
		d    time.Duration
	}{{"rgp-redemption", *rgpRedemption}, {"rgp-pending-delete", *rgpPendingDelete}, {"rgp-pending-restore", *rgpPendingRestore}} {
		if p.d <= 0 {
			log.Fatalf("mock-epp-server: invalid --%s=%s: must be > 0", p.name, p.d)
		}
	}
	start, startExplicit, err := parseClockStart(*clockStart, time.Now())
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	seed, seedExplicit, err := parseRandSeed(*randSeed)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	if m == eppsim.ModeStateless {
		set := *stateScope != string(eppsim.ScopeGlobal) || *clockStart != "" || *randSeed != "" || *deleteGrace != 0 || *rgp ||
			*clockMode != string(eppsim.ClockFrozen) || *transferWindow != defaultTransferWindow || *pollPiggyback
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "state-scope", "clock-start", "rand-seed", "delete-grace", "clock", "transfer-window", "poll-piggyback",
				"rgp", "rgp-redemption", "rgp-pending-delete", "rgp-pending-restore", "max-ds-records":
				set = true
			}
		})
		if set {
			log.Printf("mock-epp-server: warning: --state-scope, --clock-start, --clock, --rand-seed, --delete-grace, --transfer-window, --poll-piggyback, --rgp, --rgp-redemption, --rgp-pending-delete, --rgp-pending-restore and --max-ds-records are ignored in stateless mode")
		}
	}

	var sd *simseed.Seed
	if *seedPath != "" {
		if m == eppsim.ModeStateless {
			log.Printf("mock-epp-server: warning: --seed is ignored in stateless mode")
		} else if sd, err = simseed.LoadFile(*seedPath); err != nil {
			log.Fatalf("mock-epp-server: %v", err)
		}
	}

	var (
		fx      *fixture.Set
		fxWarns []string
	)
	if *fixturesPath != "" {
		if fx, fxWarns, err = fixture.LoadFile(*fixturesPath); err != nil {
			log.Fatalf("mock-epp-server: %v", err)
		}
	}

	rec, replayWarns, err := loadReplay(*replayPath)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}

	faultProf, err := loadFaultProfile(
		*faultProfile,
		*connectDelay, *loginMode, *loginFailCount,
		*responseDelay, *disconnectAfter,
		*malformedFrame, *faultMismatch,
	)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}

	rw, finishRec, err := openRecorder(*recordPath, *redactLevel, start, os.Stderr)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}

	srv, err := eppsim.NewServer(eppsim.Config{Profile: faultProf, RegistryProfile: *regProfile, TransferWindowExplicit: transferWindowExplicit(), MaxFrame: *maxFrame, Limits: limits,
		Mode: m, Auth: auth, StrictServices: *strictServices,
		ClockStart: start, RandSeed: seed, StateScope: scope, DeleteGrace: *deleteGrace,
		RGP: *rgp, RGPRedemption: *rgpRedemption, RGPPendingDelete: *rgpPendingDelete, RGPPendingRestore: *rgpPendingRestore,
		ClockMode: cm, TransferWindow: *transferWindow, PollPiggyback: *pollPiggyback, Seed: sd, Fixtures: fx,
		Replay: rec, ReplaySource: *replayPath, ReplayStrict: *replayStrict, Record: rw})
	if err != nil {
		discardRecorder(*recordPath, finishRec)
		log.Fatalf("mock-epp-server: %v", err)
	}
	cert, err := genSelfSignedCert(splitSANs(*san))
	if err != nil {
		discardRecorder(*recordPath, finishRec)
		log.Fatalf("mock-epp-server: generate cert: %v", err)
	}

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		// No ClientAuth — any EPP client can connect without credentials.
	}

	ln, err := tls.Listen("tcp", *addr, tlsCfg)
	if err != nil {
		discardRecorder(*recordPath, finishRec)
		log.Fatalf("mock-epp-server: listen %s: %v", *addr, err)
	}
	defer ln.Close() //nolint:errcheck // best-effort close in defer; server shutdown, see CONVENTIONS.md §3

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("mock-epp-server listening on %s (TLS, no client auth)", *addr)
	log.Printf("mock-epp-server: %s", modeBanner(m, explicit))
	log.Printf("mock-epp-server: version=%s", version)
	log.Printf("mock-epp-server: %s", profileBanner(srv.ProfileInfo()))
	for _, n := range srv.ProfileNotes() {
		log.Printf("mock-epp-server: %s", n)
	}
	if auth.Strict {
		ids := make([]string, 0, len(auth.Users))
		for id := range auth.Users {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		log.Printf("mock-epp-server: auth=strict users=%s", strings.Join(ids, ","))
	} else {
		log.Printf("mock-epp-server: auth=any")
	}
	log.Printf("mock-epp-server: strict-services=%t", *strictServices)
	log.Printf("mock-epp-server: state-scope=%s", scope)
	clockSrc := "real time at startup"
	if startExplicit {
		clockSrc = "from --clock-start"
	}
	log.Printf("mock-epp-server: clock-start=%s (%s; %s)", start.Format(time.RFC3339), cm, clockSrc)
	seedSrc := fmt.Sprintf("random; pass --rand-seed %d to reproduce", seed)
	if seedExplicit {
		seedSrc = "from --rand-seed"
	}
	log.Printf("mock-epp-server: rand-seed=%d (%s)", seed, seedSrc)
	graceSrc := "immediate delete"
	if *deleteGrace != 0 {
		graceSrc = "pendingDelete, purged on the virtual clock"
	}
	log.Printf("mock-epp-server: delete-grace=%s (%s)", *deleteGrace, graceSrc)
	log.Printf("mock-epp-server: rgp=%t (redemption=%s pending-delete=%s pending-restore=%s)", *rgp, *rgpRedemption, *rgpPendingDelete, *rgpPendingRestore)
	log.Printf("mock-epp-server: max-ds-records=%d", *maxDSRecords)
	windowSrc := "pending transfers auto-approve on the virtual clock"
	if *transferWindow == 0 {
		windowSrc = "auto-approval disabled"
	}
	log.Printf("mock-epp-server: transfer-window=%s (%s)", *transferWindow, windowSrc)
	log.Printf("mock-epp-server: poll-piggyback=%t", *pollPiggyback)
	log.Printf("mock-epp-server: max frame payload %d bytes", *maxFrame)

	idle := "disabled"
	if limits.IdleTimeout > 0 {
		idle = limits.IdleTimeout.String()
	}
	log.Printf("mock-epp-server: idle timeout %s", idle)
	log.Printf("mock-epp-server: max sessions %d, max check names %d, max objects %d, max queue %d",
		limits.MaxSessions, limits.MaxCheckNames, limits.MaxObjects, limits.MaxQueue)

	if sd != nil {
		log.Printf("mock-epp-server: seed=%s (%s)", *seedPath, sd.Counts())
	}
	if fx != nil {
		for _, l := range fixtureListing(*fixturesPath, fx, fxWarns) {
			log.Printf("mock-epp-server: %s", l)
		}
	}
	if sum := srv.ReplaySummary(); sum != "" {
		log.Printf("mock-epp-server: %s", sum)
	}
	for _, w := range replayWarns {
		log.Printf("mock-epp-server: %s", w)
	}
	if rw != nil {
		log.Printf("mock-epp-server: record=%s (self-tap, redact=%s)", *recordPath, *redactLevel)
	}
	if *adminAddr != "" {
		adm, err := startAdmin(*adminAddr, *adminToken, srv)
		if err != nil {
			log.Printf("mock-epp-server: %v", err)
			return
		}
		tokenNote := "no token"
		if *adminToken != "" {
			tokenNote = "token required"
		}
		log.Printf("mock-epp-server: admin listening on %s (%s)", adm.Addr(), tokenNote)
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := adm.Shutdown(sctx); err != nil {
				log.Printf("mock-epp-server: %v", err)
			}
		}()
	}
	if err := srv.Serve(ctx, ln); err != nil {
		log.Printf("mock-epp-server: serve: %v", err) // log and return; no log.Fatalf after defers (gocritic exitAfterDefer)
	}
	if finishRec != nil {
		line, err := finishRec()
		if err != nil {
			log.Printf("mock-epp-server: %v", err)
		}
		log.Printf("mock-epp-server: %s", line)
	}
}

// startAdmin starts the opt-in admin listener over c.
func startAdmin(addr, token string, c admin.Controller) (*admin.Server, error) {
	s, err := admin.Start(addr, c, admin.Options{Token: token})
	if err != nil {
		return nil, fmt.Errorf("admin: %w", err)
	}
	return s, nil
}

// splitSANs parses the -san flag value into a list of non-empty entries.
func splitSANs(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// genSelfSignedCert generates a self-signed ECDSA P-256 server certificate.
// SANs include 127.0.0.1 (IP) and localhost (DNS) so that TLS clients can
// verify the cert when connecting via either address. extraSANs adds further
// entries (IPs or DNS names), e.g. the service name when running in Docker Compose.
func genSelfSignedCert(extraSANs []string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate key: %w", err)
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Mock EPP Server"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
		// Self-signed: IsCA allows signing its own cert directly.
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	for _, s := range extraSANs {
		if ip := net.ParseIP(s); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, s)
		}
	}

	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create certificate: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("marshal private key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("build tls.Certificate: %w", err)
	}
	return tlsCert, nil
}
