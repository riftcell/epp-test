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
//	-profile-file      EPP_MOCK_PROFILE_FILE      user registry profile YAML file (exclusive with -profile; stateful only)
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
//	-grace             EPP_MOCK_GRACE             RFC 3915 grace statuses; needs -rgp (default off)
//	-add-grace         EPP_MOCK_ADD_GRACE         addPeriod length with -grace (default 0 = 5d)
//	-renew-grace       EPP_MOCK_RENEW_GRACE       renewPeriod length with -grace (default 0 = 5d)
//	-autorenew-grace   EPP_MOCK_AUTORENEW_GRACE   autoRenewPeriod length with -grace (default 0 = 45d)
//	-transfer-grace    EPP_MOCK_TRANSFER_GRACE    transferPeriod length with -grace (default 0 = 5d)
//	-exdate-mode       EPP_MOCK_EXDATE_MODE       off (default), autorenew or expire at exDate
//	-transfer-lock     EPP_MOCK_TRANSFER_LOCK     reject transfers this long after create/transfer (default 0 = off)
//	-contact-transfer  EPP_MOCK_CONTACT_TRANSFER  enable contact transfer commands (default off)
//	-host-attr         EPP_MOCK_HOST_ATTR         accept inline nameservers (domain:hostAttr); default off (2102)
//	-validate-responses EPP_MOCK_VALIDATE_RESPONSES check generated responses against the embedded schemas (default off)
//	-validate-responses-include-replay EPP_MOCK_VALIDATE_RESPONSES_INCLUDE_REPLAY also check replay and fixture responses (default off)
//	-poll-format       EPP_MOCK_POLL_FORMAT       poll message format: generic (default) or profile (registry-specific payloads)
//	-restore-mode      EPP_MOCK_RESTORE_MODE      rgp:restore flow: report (two-step, default) or request (restore at once)
//	-poll-events       EPP_MOCK_POLL_EVENTS       server-initiated poll classes: purge,expiry,autorenew,restore,status,registry_lock,registry_unlock,suspend,reinstate,contact_cleanup or all
//	-poll-event-pandata EPP_MOCK_POLL_EVENT_PANDATA attach domain:panData to registry_lock/unlock, suspend, reinstate messages (default off)
//	-pending-actions   EPP_MOCK_PENDING_ACTIONS   commands that become pending actions awaiting approval: create,renew,transfer,update or all (default off)
//	-contact-cleanup-interval EPP_MOCK_CONTACT_CLEANUP_INTERVAL delete unreferenced contacts each time the virtual clock crosses this interval (default off)
//	-quarantine        EPP_MOCK_QUARANTINE        EURid-style quarantine after delete or expiry, restorable by renew (default off)
//	-transfer-window   EPP_MOCK_TRANSFER_WINDOW   auto-approve pending transfers after this long (default 15s, 0 disables)
//	-poll-piggyback    EPP_MOCK_POLL_PIGGYBACK    add msgQ to every logged-in response (true|false)
//	-seed              EPP_MOCK_SEED              YAML seed file loaded at startup and restored by reset
//	-seed-yaml         EPP_MOCK_SEED_YAML         inline seed YAML or base64 (exclusive with -seed)
//	-fault-profile-yaml EPP_MOCK_FAULT_PROFILE_YAML inline fault profile YAML or base64 (exclusive with -fault-profile)
//	-split-writes      EPP_MOCK_SPLIT_WRITES      <bytes>[,<delay>] write each response in chunks
//	-fixtures          EPP_MOCK_FIXTURES          YAML response fixtures (fault -> fixture -> replay -> profile -> core)
//	-replay            EPP_MOCK_REPLAY            recording replayed as response fixtures after -fixtures
//	-replay-strict     EPP_MOCK_REPLAY_STRICT     unmatched commands get 2400 instead of falling through (needs -replay)
//	-record            EPP_MOCK_RECORD            write a redacted 0600 recording of every exchange this mock serves (self-tap)
//	-redact            EPP_MOCK_REDACT            redaction level for -record: strict (default), names or none
//	-admin-addr        EPP_MOCK_ADMIN_ADDR        opt-in HTTP admin listener (default: none)
//	-admin-token       EPP_MOCK_ADMIN_TOKEN       bearer token for the admin listener (required off loopback)
//	-san               EPP_MOCK_SAN               comma-separated extra certificate SANs (IPs and DNS names)
//	-tls-cert          EPP_MOCK_TLS_CERT          PEM server certificate to use instead of a generated one (needs -tls-key)
//	-tls-key           EPP_MOCK_TLS_KEY           PEM private key for -tls-cert
//	-ca-file           EPP_MOCK_CA_FILE           write the generated CA certificate PEM to this path (0644); also served at GET /ca.pem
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
//	mock-epp-server healthcheck [-target auto|epp|rri] [-addr host:port] [-timeout 3s]  exit 0 if a mock server answers, else 1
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
	"crypto/sha256"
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
	"github.com/riftcell/epp-test/internal/eppsim/promreg"
	simseed "github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/internal/healthprobe"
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

	envMode             = "EPP_MOCK_MODE"
	envAuth             = "EPP_MOCK_AUTH"
	envAuthFile         = "EPP_MOCK_AUTH_FILE"
	envAuthUsers        = "EPP_MOCK_AUTH_USERS"
	envStrictServices   = "EPP_MOCK_STRICT_SERVICES"
	envStateScope       = "EPP_MOCK_STATE_SCOPE"
	envClockStart       = "EPP_MOCK_CLOCK_START"
	envRandSeed         = "EPP_MOCK_RAND_SEED"
	envFaultProfileYAML = "EPP_MOCK_FAULT_PROFILE_YAML"
	envSeedYAML         = "EPP_MOCK_SEED_YAML"
	envSplitWrites      = "EPP_MOCK_SPLIT_WRITES"
	envDeleteGrace      = "EPP_MOCK_DELETE_GRACE"
	envClock            = "EPP_MOCK_CLOCK"
	envTransferWindow   = "EPP_MOCK_TRANSFER_WINDOW"
	envPollPiggyback    = "EPP_MOCK_POLL_PIGGYBACK"
	envSeed             = "EPP_MOCK_SEED"
	envFixtures         = "EPP_MOCK_FIXTURES"
	envProfile          = "EPP_MOCK_PROFILE"
	envProfileFile      = "EPP_MOCK_PROFILE_FILE"
	envAdminAddr        = "EPP_MOCK_ADMIN_ADDR"
	envAdminToken       = "EPP_MOCK_ADMIN_TOKEN" //nolint:gosec // env var name, not a credential
	envSAN              = "EPP_MOCK_SAN"
	envTLSCert          = "EPP_MOCK_TLS_CERT"
	envTLSKey           = "EPP_MOCK_TLS_KEY"
	envCAFile           = "EPP_MOCK_CA_FILE"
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
func transferWindowExplicit(explicit map[string]bool) bool {
	if strings.TrimSpace(os.Getenv(envTransferWindow)) != "" {
		return true
	}
	return explicit["transfer-window"]
}

// settingExplicit reports whether a lifecycle setting was set by flag or env, so a profile default never overrides it.
func settingExplicit(given map[string]bool, flagName, envName string) bool {
	return given[flagName] || strings.TrimSpace(os.Getenv(envName)) != ""
}

// explicitSettings fills eppsim.ExplicitSettings from the command line and environment.
func explicitSettings(given map[string]bool) eppsim.ExplicitSettings {
	return eppsim.ExplicitSettings{
		Grace:           settingExplicit(given, "grace", envGrace),
		AddGrace:        settingExplicit(given, "add-grace", envAddGrace),
		RenewGrace:      settingExplicit(given, "renew-grace", envRenewGrace),
		AutoRenewGrace:  settingExplicit(given, "autorenew-grace", envAutoRenewGrace),
		TransferGrace:   settingExplicit(given, "transfer-grace", envTransferGrace),
		ExDateMode:      settingExplicit(given, "exdate-mode", envExdateMode),
		TransferLock:    settingExplicit(given, "transfer-lock", envTransferLock),
		ContactTransfer: settingExplicit(given, "contact-transfer", envContactTransfer),
		HostAttr:        settingExplicit(given, "host-attr", envHostAttr),
		RestoreMode:     settingExplicit(given, "restore-mode", envRestoreMode),
		PollFormat:      settingExplicit(given, "poll-format", envPollFormat),
		RGP:             settingExplicit(given, "rgp", envRGP),
		DeleteGrace:     settingExplicit(given, "delete-grace", envDeleteGrace),
		Quarantine:      settingExplicit(given, "quarantine", envQuarantine),
	}
}

// explicitFlags returns the names of the flags set on fs's command line (flag.Visit
// semantics: defaults are not included).
func explicitFlags(fs *flag.FlagSet) map[string]bool {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	return set
}

// userProfileBanner is the startup log line payload for a --profile-file profile; it never includes file contents.
func userProfileBanner(i profile.Info, path string) string {
	return fmt.Sprintf("profile=%s (user-defined, not verified; base=%s; file=%s)", i.Name, i.Base, path)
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
	explicit map[string]bool,
	profilePath,
	connectDelay, loginMode string,
	loginFailCount int,
	responseDelay string,
	disconnectAfter int,
	malformedFrame, faultMismatch string,
	inlineYAML, splitWrites string,
) (fault.FaultProfile, error) {
	var (
		faultProf fault.FaultProfile
		err       error
	)
	switch {
	case profilePath != "" && inlineYAML != "":
		return fault.FaultProfile{}, inputError{errors.New("--fault-profile and --fault-profile-yaml are mutually exclusive")}
	case inlineYAML != "":
		data, derr := decodeInlineOrBase64("--fault-profile-yaml/"+envFaultProfileYAML, inlineYAML)
		if derr != nil {
			return fault.FaultProfile{}, inputError{derr}
		}
		if faultProf, err = fault.ParseProfileRaw(data); err != nil {
			return fault.FaultProfile{}, inputError{fmt.Errorf("--fault-profile-yaml: %w", err)}
		}
	default:
		if faultProf, err = fault.LoadProfile(profilePath); err != nil {
			return fault.FaultProfile{}, fmt.Errorf("load fault faultProf: %w", err)
		}
	}
	if splitWrites != "" {
		if _, _, serr := fault.ParseSplitWrites("split_writes", splitWrites); serr != nil {
			return fault.FaultProfile{}, inputError{serr}
		}
		faultProf.SplitWrites = splitWrites
	}

	// Override YAML with any CLI flags that were explicitly set.
	for name := range explicit {
		switch name {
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
	}

	// ParseDurations is called here (after overrides) not in LoadProfile.
	// This is the single call that resolves all duration strings to time.Duration.
	if err := faultProf.ParseDurations(); err != nil {
		return fault.FaultProfile{}, newInputErr(inlineYAML != "", err)
	}
	if err := faultProf.Validate(); err != nil {
		return fault.FaultProfile{}, newInputErr(inlineYAML != "", err)
	}
	return faultProf, nil
}

// inputError marks a fault-loading error caused by an input added after v1.4
// (inline fault YAML, split writes). run exits 2 for these; every other
// fault-loading error keeps the v1.4 behaviour (logged, exit 1).
type inputError struct{ err error }

func (e inputError) Error() string { return e.err.Error() }
func (e inputError) Unwrap() error { return e.err }

// newInputErr wraps err as an inputError when the profile came from a new input.
func newInputErr(fromNewInput bool, err error) error {
	if fromNewInput {
		return inputError{err}
	}
	return err
}

func main() {
	os.Exit(run(os.Args[1:]))
}

// envDefaults holds the flag defaults derived from environment variables.
type envDefaults struct {
	maxFrame, maxSessions, maxObjects, maxQueue, maxCheckNames, maxDSRecords int
	idle, grace, rgpRed, rgpPD, rgpPR, window                                time.Duration
	rgp, piggy, strict, rStrict, allowNL                                     bool
	life                                                                     lifecycleEnv
}

// loadEnvDefaults reads and validates every environment-derived flag default.
func loadEnvDefaults() (envDefaults, error) {
	var (
		e   envDefaults
		err error
	)
	if e.maxFrame, err = defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame); err != nil {
		return e, err
	}
	def := eppsim.DefaultLimits()
	if e.idle, err = envDuration(envIdleTimeout, def.IdleTimeout); err != nil {
		return e, err
	}
	if e.grace, err = envDurationNone(envDeleteGrace, 0); err != nil {
		return e, err
	}
	if e.rgp, err = envBool(envRGP, false); err != nil {
		return e, err
	}
	if e.rgpRed, err = envDurationNone(envRGPRedemption, eppsim.DefaultRGPRedemption); err != nil {
		return e, err
	}
	if e.rgpPD, err = envDurationNone(envRGPPendingDelete, eppsim.DefaultRGPPendingDelete); err != nil {
		return e, err
	}
	if e.rgpPR, err = envDurationNone(envRGPPendingRestore, eppsim.DefaultRGPPendingRestore); err != nil {
		return e, err
	}
	if e.life, err = loadLifecycleEnv(); err != nil {
		return e, err
	}
	if e.window, err = envDuration(envTransferWindow, eppsim.DefaultTransferWindow); err != nil {
		return e, err
	}
	if e.piggy, err = envBool(envPollPiggyback, false); err != nil {
		return e, err
	}
	for _, it := range []struct {
		dst *int
		key string
		fb  int
	}{
		{&e.maxSessions, envMaxSessions, def.MaxSessions},
		{&e.maxObjects, envMaxObjects, def.MaxObjects},
		{&e.maxQueue, envMaxQueue, def.MaxQueue},
		{&e.maxCheckNames, envMaxCheckNames, def.MaxCheckNames},
		{&e.maxDSRecords, envMaxDSRecords, def.MaxDSRecords},
	} {
		if *it.dst, err = envInt(it.key, it.fb); err != nil {
			return e, err
		}
	}
	if e.strict, err = envBool(envStrictServices, false); err != nil {
		return e, err
	}
	if e.rStrict, err = envBool(envReplayStrict, false); err != nil {
		return e, err
	}
	if e.allowNL, err = envBool(envAllowNonLoopback, false); err != nil {
		return e, err
	}
	return e, nil
}

// options holds the pointers to every registered flag value.
type options struct {
	addr              *string
	faultProfile      *string
	faultProfileYAML  *string
	seedYAML          *string
	splitWrites       *string
	connectDelay      *string
	loginMode         *string
	loginFailCount    *int
	responseDelay     *string
	disconnectAfter   *int
	malformedFrame    *string
	faultMismatch     *string
	maxFrame          *int
	idleTimeout       *time.Duration
	maxSessions       *int
	maxObjects        *int
	maxQueue          *int
	maxCheckNames     *int
	maxDSRecords      *int
	mode              *string
	authMode          *string
	authFile          *string
	strictServices    *bool
	stateScope        *string
	clockStart        *string
	randSeed          *string
	deleteGrace       *time.Duration
	rgp               *bool
	rgpRedemption     *time.Duration
	rgpPendingDelete  *time.Duration
	rgpPendingRestore *time.Duration
	life              lifecycleFlags
	xsd               xsdOpts
	clockMode         *string
	transferWindow    *time.Duration
	pollPiggyback     *bool
	seedPath          *string
	adminAddr         *string
	adminToken        *string
	san               *string
	tlsCert           *string
	tlsKey            *string
	caFile            *string
	regProfile        *string
	profileFile       *string
	fixturesPath      *string
	replayPath        *string
	replayStrict      *bool
	recordPath        *string
	redactLevel       *string
	upstream          *string
	upstreamCert      *string
	upstreamKey       *string
	upstreamCA        *string
	allowNonLoopback  *bool
}

// registerFlags registers every mock-epp-server flag on fs, with env-derived defaults.
func registerFlags(fs *flag.FlagSet, env envDefaults) *options {
	addr := fs.String("addr", defaultListenAddr(envAddr, fallbackAddr), "TCP address to listen on (host:port); default from $EPP_MOCK_ADDR, else 127.0.0.1:7700")
	faultProfile := fs.String("fault-profile", "", "path to YAML fault profile for fault injection (flags override YAML values); not the registry --profile")
	faultProfileYAML := fs.String("fault-profile-yaml", envString(envFaultProfileYAML, ""), "inline fault profile YAML or base64; mutually exclusive with -fault-profile; default from $EPP_MOCK_FAULT_PROFILE_YAML")
	splitWrites := fs.String("split-writes", envString(envSplitWrites, ""), "write each response in chunks: <bytes>[,<delay>], e.g. 5,10ms; default from $EPP_MOCK_SPLIT_WRITES")
	connectDelay := fs.String("connect-delay", "", "sleep before TLS greeting (e.g. 2s, 500ms) [D-05]")
	loginMode := fs.String("login-mode", "", "login fault: always|flap|hang|disconnect [D-03]")
	loginFailCount := fs.Int("login-fail-count", 0, "login failures before allow in flap mode [D-03]")
	responseDelay := fs.String("response-delay", "", "global response delay: a duration (100ms) or a range (50ms-500ms, drawn per response; seeded by -rand-seed) [D-06]")
	disconnectAfter := fs.Int("disconnect-after", 0, "close after N operations, 0=disabled [D-04]")
	malformedFrame := fs.String("malformed-frame", "", "length_overflow|length_huge|zero_length|short_header|truncate_close|invalid_xml|garbage [D-07]")
	faultMismatch := fs.String("fault-mismatch", "", "op substring for mismatch response (e.g. domain:create) [D-08]")
	maxFrame := fs.Int("max-frame", env.maxFrame, "maximum frame payload in bytes; larger frames are logged and the connection closed; default from $EPP_MOCK_MAX_FRAME, else 1048576")
	idleTimeout := fs.Duration("idle-timeout", env.idle, "close a connection after this long without a complete frame; 0 disables; default from $EPP_MOCK_IDLE_TIMEOUT, else 5m")
	maxSessions := fs.Int("max-sessions", env.maxSessions, "maximum concurrent connections; extra connections are logged and closed before the greeting; default from $EPP_MOCK_MAX_SESSIONS, else 256")
	maxObjects := fs.Int("max-objects", env.maxObjects, "maximum stored objects per registry (domains + contacts + hosts); more get 2400; default from $EPP_MOCK_MAX_OBJECTS, else 100000")
	maxQueue := fs.Int("max-queue", env.maxQueue, "maximum messages per registrar poll queue; new messages are dropped and logged when full; default from $EPP_MOCK_MAX_QUEUE, else 10000")
	maxCheckNames := fs.Int("max-check-names", env.maxCheckNames, "maximum names per check command; more get result 2306; default from $EPP_MOCK_MAX_CHECK_NAMES, else 100")
	maxDSRecords := fs.Int("max-ds-records", env.maxDSRecords, "maximum secDNS DS records per domain; more get result 2306; default from $EPP_MOCK_MAX_DS_RECORDS, else 8")
	mode := fs.String("mode", envString(envMode, string(eppsim.ModeStateful)), "stateful|stateless; stateless restores v1.2.2 always-succeeds behaviour; default from $EPP_MOCK_MODE, else stateful")
	authMode := fs.String("auth", envString(envAuth, "any"), "any|strict; strict accepts only configured clID/password pairs (2200 otherwise); default from $EPP_MOCK_AUTH, else any")
	authFile := fs.String("auth-file", envString(envAuthFile, ""), "YAML file of users (users: [{id, password}]) for -auth strict; default from $EPP_MOCK_AUTH_FILE")
	strictServices := fs.Bool("strict-services", env.strict, "reject undeclared object (2307) and extension (2103) namespaces; default from $EPP_MOCK_STRICT_SERVICES, else false")
	stateScope := fs.String("state-scope", envString(envStateScope, string(eppsim.ScopeGlobal)), "global|registrar|connection; registry sharing across connections; default from $EPP_MOCK_STATE_SCOPE, else global")
	clockStart := fs.String("clock-start", envString(envClockStart, ""), "RFC 3339 start of the virtual clock (frozen or running), e.g. 2026-01-15T10:00:00Z; default from $EPP_MOCK_CLOCK_START, else real time at startup")
	randSeed := fs.String("rand-seed", envString(envRandSeed, ""), "unsigned integer seed for generated authInfo; default from $EPP_MOCK_RAND_SEED, else random (logged)")
	deleteGrace := fs.Duration("delete-grace", env.grace, "keep deleted domains in pendingDelete for this long on the virtual clock (delete answers 1001); 0 deletes immediately; default from $EPP_MOCK_DELETE_GRACE, else 0")
	rgp := fs.Bool("rgp", env.rgp, "enable the RFC 3915 redemption grace period: delete answers 1001 and the domain enters redemptionPeriod, restorable with rgp:restore; wins over --delete-grace; default from $EPP_MOCK_RGP, else false")
	rgpRedemption := fs.Duration("rgp-redemption", env.rgpRed, "RGP redemptionPeriod length on the virtual clock; default from $EPP_MOCK_RGP_REDEMPTION, else 720h (30 days)")
	rgpPendingDelete := fs.Duration("rgp-pending-delete", env.rgpPD, "RGP pendingDelete length after the redemptionPeriod; default from $EPP_MOCK_RGP_PENDING_DELETE, else 120h (5 days)")
	rgpPendingRestore := fs.Duration("rgp-pending-restore", env.rgpPR, "window for the restore report after a restore request; default from $EPP_MOCK_RGP_PENDING_RESTORE, else 168h (7 days)")
	life := registerLifecycleFlags(fs, env.life)
	xsd := registerXSDFlags(fs)
	clockMode := fs.String("clock", envString(envClock, string(eppsim.ClockFrozen)), "frozen|running; running makes the virtual clock follow real time from --clock-start; default from $EPP_MOCK_CLOCK, else frozen")
	transferWindow := fs.Duration("transfer-window", env.window, "auto-approve pending domain transfers after this long on the virtual clock; 0 disables; default from $EPP_MOCK_TRANSFER_WINDOW, else 15s")
	pollPiggyback := fs.Bool("poll-piggyback", env.piggy, "add <msgQ count id/> to every logged-in response while the poll queue is non-empty; default from $EPP_MOCK_POLL_PIGGYBACK, else false")
	seedPath := fs.String("seed", envString(envSeed, ""), "YAML seed file loaded into the registry at startup and restored by reset; default from $EPP_MOCK_SEED")
	seedYAML := fs.String("seed-yaml", envString(envSeedYAML, ""), "inline seed YAML or base64 (same schema as -seed); mutually exclusive with -seed; default from $EPP_MOCK_SEED_YAML")
	adminAddr := fs.String("admin-addr", envString(envAdminAddr, ""), "opt-in HTTP admin listener (host:port), e.g. 127.0.0.1:8700; unset = no listener; non-loopback needs --admin-token; default from $EPP_MOCK_ADMIN_ADDR")
	adminToken := fs.String("admin-token", envString(envAdminToken, ""), "bearer token for the admin listener (prefer $EPP_MOCK_ADMIN_TOKEN: flags are visible in process lists)")
	san := fs.String("san", envString(envSAN, ""), "comma-separated extra cert SANs (hostnames or IPs), e.g. a Docker Compose service name (default from $EPP_MOCK_SAN)")
	tlsCert := fs.String("tls-cert", envString(envTLSCert, ""), "PEM server certificate file instead of a generated CA-signed one; needs -tls-key; default from $EPP_MOCK_TLS_CERT")
	tlsKey := fs.String("tls-key", envString(envTLSKey, ""), "PEM private key file for -tls-cert; default from $EPP_MOCK_TLS_KEY")
	caFile := fs.String("ca-file", envString(envCAFile, ""), "write the generated CA certificate PEM to this path (0644) so clients can verify the server; default from $EPP_MOCK_CA_FILE")
	profileFile := fs.String("profile-file", envString(envProfileFile, ""), "path to a user registry profile YAML (data only; base: inherits a built-in profile); unverified; mutually exclusive with --profile; stateful only; default from $EPP_MOCK_PROFILE_FILE")
	regProfile := fs.String("profile", envString(envProfile, "generic"), "registry profile: generic|nicat|internetx|eurid; named profiles are modelled on public registry documentation ("+profile.Provenance+") and need --mode=stateful; not the same as -fault-profile (fault injection); default from $EPP_MOCK_PROFILE, else generic")
	fixturesPath := fs.String("fixtures", envString(envFixtures, ""), "YAML response fixture file layered ahead of the stateful core (fault -> fixture -> replay -> profile -> core); validate with 'mock-epp-server fixtures lint <file>'; default from $EPP_MOCK_FIXTURES")
	replayPath := fs.String("replay", envString(envReplay, ""), "Phase 16 recording to replay as response fixtures after --fixtures (fault -> fixtures -> replay -> profile -> core); create one with 'mock-epp-server recording import'; default from $EPP_MOCK_REPLAY")
	replayStrict := fs.Bool("replay-strict", env.rStrict, "answer commands with no (or no more) recorded response with 2400 instead of falling through; needs --replay; default from $EPP_MOCK_REPLAY_STRICT, else false")
	recordPath := fs.String("record", envString(envRecord, ""), "write a redacted recording (0600, must not exist) of every exchange this mock serves (self-tap); with --upstream it records the proxy session instead; default from $EPP_MOCK_RECORD")
	redactLevel := fs.String("redact", envString(envRedact, "strict"), "redaction level for --record: strict|names|none; none stores credentials and personal data unredacted; default from $EPP_MOCK_REDACT, else strict")
	upstream := fs.String("upstream", envString(envUpstream, ""), "run as a recording proxy to this fixed host:port (verified TLS); needs --record; binds to loopback unless --allow-nonloopback-proxy; default from $EPP_MOCK_UPSTREAM")
	upstreamCert := fs.String("upstream-cert", envString(envUpstreamCert, ""), "PEM client certificate file for upstream mutual TLS (mount it; never bake it into an image); default from $EPP_MOCK_UPSTREAM_CERT")
	upstreamKey := fs.String("upstream-key", envString(envUpstreamKey, ""), "PEM client key file for upstream mutual TLS (mount it; never bake it into an image); default from $EPP_MOCK_UPSTREAM_KEY")
	upstreamCA := fs.String("upstream-ca", envString(envUpstreamCA, ""), "PEM CA bundle for verifying the upstream; default from $EPP_MOCK_UPSTREAM_CA, else system roots")
	allowNonLoopback := fs.Bool("allow-nonloopback-proxy", env.allowNL, "allow the recording proxy to listen on a non-loopback address (needed in Docker); default from $EPP_MOCK_ALLOW_NONLOOPBACK_PROXY, else false")
	_ = fs.Bool("version", false, "print the version (mock-epp-server <version>) and exit")
	return &options{
		addr:              addr,
		faultProfile:      faultProfile,
		faultProfileYAML:  faultProfileYAML,
		seedYAML:          seedYAML,
		splitWrites:       splitWrites,
		connectDelay:      connectDelay,
		loginMode:         loginMode,
		loginFailCount:    loginFailCount,
		responseDelay:     responseDelay,
		disconnectAfter:   disconnectAfter,
		malformedFrame:    malformedFrame,
		faultMismatch:     faultMismatch,
		maxFrame:          maxFrame,
		idleTimeout:       idleTimeout,
		maxSessions:       maxSessions,
		maxObjects:        maxObjects,
		maxQueue:          maxQueue,
		maxCheckNames:     maxCheckNames,
		maxDSRecords:      maxDSRecords,
		mode:              mode,
		authMode:          authMode,
		authFile:          authFile,
		strictServices:    strictServices,
		stateScope:        stateScope,
		clockStart:        clockStart,
		randSeed:          randSeed,
		deleteGrace:       deleteGrace,
		rgp:               rgp,
		rgpRedemption:     rgpRedemption,
		rgpPendingDelete:  rgpPendingDelete,
		rgpPendingRestore: rgpPendingRestore,
		life:              life,
		xsd:               xsd,
		clockMode:         clockMode,
		transferWindow:    transferWindow,
		pollPiggyback:     pollPiggyback,
		seedPath:          seedPath,
		adminAddr:         adminAddr,
		adminToken:        adminToken,
		san:               san,
		tlsCert:           tlsCert,
		tlsKey:            tlsKey,
		caFile:            caFile,
		regProfile:        regProfile,
		profileFile:       profileFile,
		fixturesPath:      fixturesPath,
		replayPath:        replayPath,
		replayStrict:      replayStrict,
		recordPath:        recordPath,
		redactLevel:       redactLevel,
		upstream:          upstream,
		upstreamCert:      upstreamCert,
		upstreamKey:       upstreamKey,
		upstreamCA:        upstreamCA,
		allowNonLoopback:  allowNonLoopback,
	}
}

// run is the testable entry point: it returns the process exit code and never calls os.Exit.
func run(args []string) int {
	if len(args) > 0 && args[0] == "fixtures" {
		return runFixtures(args[1:], os.Stdout, os.Stderr) // D-15: before any flag/env parsing
	}
	if len(args) > 0 && args[0] == "recording" {
		return runRecording(args[1:], os.Stdin, os.Stdout, os.Stderr) // Phase 16: before any flag/env parsing
	}
	if len(args) > 0 && args[0] == "healthcheck" {
		return runHealthcheck(args[1:], os.Stdout, os.Stderr) // before wantsVersion/env parsing: unrelated env must not affect health
	}
	if wantsVersion(args) {
		fmt.Println("mock-epp-server " + version)
		return 0
	}
	env, err := loadEnvDefaults()
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	fs := flag.NewFlagSet("mock-epp-server", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	o := registerFlags(fs, env)
	args = rewriteNoneArgs(args)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	given := explicitFlags(fs)

	faultFlagsSet := false
	for name := range given {
		switch name {
		case "connect-delay", "login-mode", "login-fail-count", "response-delay", "disconnect-after", "malformed-frame", "fault-mismatch", "split-writes", "fault-profile-yaml":
			faultFlagsSet = true
		}
	}
	pf := proxyFlags{
		Upstream: *o.upstream, Cert: *o.upstreamCert, Key: *o.upstreamKey, CA: *o.upstreamCA, Record: *o.recordPath, Addr: *o.addr,
		AllowNonLoopback: *o.allowNonLoopback, Fixtures: *o.fixturesPath, Replay: *o.replayPath, Seed: *o.seedPath, Profile: *o.regProfile, ProfileFile: *o.profileFile,
		FaultProfile: *o.faultProfile, FaultProfileYAML: *o.faultProfileYAML, SeedYAML: *o.seedYAML, SplitWrites: *o.splitWrites, AdminAddr: *o.adminAddr, Mode: *o.mode, ReplayStrict: *o.replayStrict, FaultFlagsSet: faultFlagsSet,
		SimFlagsSet: simFlagsSet(given),
	}
	if given["mode"] && *o.mode == string(eppsim.ModeStateful) {
		pf.SimFlagsSet = append(pf.SimFlagsSet, "mode stateful")
	}
	if *o.upstream != "" {
		for _, w := range proxyEnvWarnings(os.Getenv, given) {
			log.Printf("mock-epp-server: warning: %s", w)
		}
	}
	if err := validateProxy(pf); err != nil {
		fmt.Fprintf(os.Stderr, "mock-epp-server: %s\n", strings.ReplaceAll(err.Error(), "\n", "\nmock-epp-server: "))
		return 2
	}

	if _, err := record.ParseLevel(*o.redactLevel); err != nil {
		fmt.Fprintf(os.Stderr, "mock-epp-server: --redact: %v\n", err)
		return 2
	}
	if *o.recordPath == "" {
		redactSet := given["redact"]
		if _, ok := os.LookupEnv(envRedact); ok {
			redactSet = true
		}
		if redactSet {
			log.Printf("mock-epp-server: warning: --redact is ignored without --record")
		}
	}

	if *o.replayStrict && *o.replayPath == "" {
		fmt.Fprintln(os.Stderr, "mock-epp-server: --replay-strict needs --replay")
		return 2
	}

	if *o.maxFrame < 1 {
		log.Printf("mock-epp-server: -max-frame must be >= 1, got %d", *o.maxFrame)
		return 1
	}

	if *o.upstream != "" {
		proxyMain(pf, *o.redactLevel, *o.san, *o.maxFrame, *o.idleTimeout)
		return 0
	}

	limits := eppsim.Limits{
		IdleTimeout:   *o.idleTimeout,
		MaxSessions:   *o.maxSessions,
		MaxObjects:    *o.maxObjects,
		MaxQueue:      *o.maxQueue,
		MaxCheckNames: *o.maxCheckNames,
		MaxDSRecords:  *o.maxDSRecords,
	}
	if err := limits.Validate(); err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}

	if *o.adminAddr != "" {
		if err := admin.ValidateBind(*o.adminAddr, *o.adminToken); err != nil {
			log.Printf("mock-epp-server: %v", err)
			return 1
		}
		if *o.adminAddr == *o.addr {
			log.Printf("mock-epp-server: --admin-addr must differ from --addr")
			return 1
		}
	} else if *o.adminToken != "" {
		log.Printf("mock-epp-server: warning: --admin-token is set but --admin-addr is not; no admin listener")
	}

	m, err := eppsim.ParseMode(*o.mode)
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	var userProf *profile.Profile
	if *o.profileFile != "" {
		if given["profile"] || strings.TrimSpace(os.Getenv(envProfile)) != "" {
			fmt.Fprintln(os.Stderr, "mock-epp-server: --profile-file cannot be combined with --profile / "+envProfile)
			return 2
		}
		up, err := profile.LoadFile(*o.profileFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", err)
			return 2
		}
		if err := eppsim.CheckUserProfile(up, m); err != nil {
			fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", err)
			return 2
		}
		userProf = up
	} else if _, err := eppsim.CheckProfile(*o.regProfile, m); err != nil {
		fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", err)
		return 2 // D-08: startup error, usage-class exit code
	}
	if *o.life.lifecycleDefaults {
		regName := *o.regProfile
		if userProf != nil {
			regName = ""
		}
		if err := eppsim.CheckLifecycleDefaults(regName, userProf, m); err != nil {
			fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", err)
			return 2
		}
	}
	explicit := strings.TrimSpace(os.Getenv(envMode)) != ""
	if given["mode"] {
		explicit = true
	}
	auth, warnings, err := buildAuthConfig(*o.authMode, *o.authFile, os.Getenv(envAuthUsers))
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	for _, w := range warnings {
		log.Printf("mock-epp-server: warning: %s", w)
	}
	if m == eppsim.ModeStateless && (auth.Strict || *o.strictServices) {
		log.Printf("mock-epp-server: warning: --auth and --strict-services are ignored in stateless mode")
	}

	scope, err := eppsim.ParseStateScope(*o.stateScope)
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	cm, err := eppsim.ParseClockMode(*o.clockMode)
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	if *o.transferWindow < 0 {
		log.Printf("mock-epp-server: invalid --transfer-window=%s: must be >= 0", *o.transferWindow)
		return 1
	}
	if *o.deleteGrace < 0 && *o.deleteGrace != store.DurationNone {
		log.Printf("mock-epp-server: invalid --delete-grace=%s: must be >= 0", *o.deleteGrace)
		return 1
	}
	for _, p := range []struct {
		name string
		d    time.Duration
	}{{"rgp-redemption", *o.rgpRedemption}, {"rgp-pending-delete", *o.rgpPendingDelete}, {"rgp-pending-restore", *o.rgpPendingRestore}} {
		if p.d <= 0 && p.d != store.DurationNone {
			log.Printf("mock-epp-server: invalid --%s=%s: must be > 0", p.name, p.d)
			return 1
		}
	}
	if _, err := store.ParsePendingActions(*o.life.pendingActions); err != nil {
		log.Printf("mock-epp-server: invalid --pending-actions: %v", err)
		return 2
	}
	if _, err := store.ParseRestoreMode(*o.life.restoreMode); err != nil {
		log.Printf("mock-epp-server: invalid --restore-mode: %v", err)
		return 2
	}
	if _, err := store.ParsePollFormat(*o.life.pollFormat); err != nil {
		log.Printf("mock-epp-server: invalid --poll-format: %v", err)
		return 2
	}
	if err := o.xsd.validate(); err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 2
	}
	xsdVal, err := o.xsd.loadExtra()
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 2
	}
	// With a profile file the grace/rgp pairing is checked on the effective config by NewServer.
	if err := o.life.validate(*o.rgp || userProf != nil); err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	start, startExplicit, err := parseClockStart(*o.clockStart, time.Now())
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	seed, seedExplicit, err := parseRandSeed(*o.randSeed)
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	if *o.faultProfile != "" && *o.faultProfileYAML != "" {
		fmt.Fprintln(os.Stderr, "mock-epp-server: --fault-profile and --fault-profile-yaml are mutually exclusive")
		return 2
	}
	if *o.seedPath != "" && *o.seedYAML != "" {
		fmt.Fprintln(os.Stderr, "mock-epp-server: --seed and --seed-yaml are mutually exclusive")
		return 2
	}
	faultProf, err := loadFaultProfile(
		given,
		*o.faultProfile,
		*o.connectDelay, *o.loginMode, *o.loginFailCount,
		*o.responseDelay, *o.disconnectAfter,
		*o.malformedFrame, *o.faultMismatch,
		*o.faultProfileYAML, *o.splitWrites,
	)
	if err != nil {
		var ie inputError
		if errors.As(err, &ie) {
			fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", err)
			return 2
		}
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	if m == eppsim.ModeStateless {
		set := *o.stateScope != string(eppsim.ScopeGlobal) || *o.clockStart != "" || (*o.randSeed != "" && !faultProf.HasDelayRange()) || *o.deleteGrace != 0 || *o.rgp ||
			*o.clockMode != string(eppsim.ClockFrozen) || *o.transferWindow != eppsim.DefaultTransferWindow || *o.pollPiggyback
		for name := range given {
			switch name {
			case "rand-seed":
				set = set || !faultProf.HasDelayRange()
			case "state-scope", "clock-start", "delete-grace", "clock", "transfer-window", "poll-piggyback",
				"rgp", "rgp-redemption", "rgp-pending-delete", "rgp-pending-restore", "max-ds-records":
				set = true
			default:
				if lifecycleFlagNames[name] {
					set = true
				}
			}
		}
		if set {
			log.Printf("mock-epp-server: warning: --state-scope, --clock-start, --clock, --rand-seed, --delete-grace, --transfer-window, --poll-piggyback, --rgp, --rgp-redemption, --rgp-pending-delete, --rgp-pending-restore, --max-ds-records and the lifecycle flags (--grace, --exdate-mode, --transfer-lock, --poll-events, ...) are ignored in stateless mode")
		}
	}

	var sd *simseed.Seed
	if *o.seedYAML != "" {
		if m == eppsim.ModeStateless {
			log.Printf("mock-epp-server: warning: --seed-yaml is ignored in stateless mode")
		} else {
			data, derr := decodeInlineOrBase64("--seed-yaml/"+envSeedYAML, *o.seedYAML)
			if derr == nil {
				sd, derr = simseed.Parse("inline seed", data)
			}
			if derr != nil {
				fmt.Fprintf(os.Stderr, "mock-epp-server: %v\n", derr)
				return 2
			}
		}
	}
	if *o.seedPath != "" {
		if m == eppsim.ModeStateless {
			log.Printf("mock-epp-server: warning: --seed is ignored in stateless mode")
		} else if sd, err = simseed.LoadFile(*o.seedPath); err != nil {
			log.Printf("mock-epp-server: %v", err)
			return 1
		}
	}

	var (
		fx      *fixture.Set
		fxWarns []string
	)
	if *o.fixturesPath != "" {
		if fx, fxWarns, err = fixture.LoadFile(*o.fixturesPath); err != nil {
			log.Printf("mock-epp-server: %v", err)
			return 1
		}
	}

	rec, replayWarns, err := loadReplay(*o.replayPath)
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}

	if (*o.tlsCert == "") != (*o.tlsKey == "") {
		log.Printf("mock-epp-server: -tls-cert and -tls-key must be given together")
		return 2
	}
	var (
		cert  tls.Certificate
		caPEM []byte
		// caFingerprint is logged after the v1.4 startup lines so their order is unchanged.
		caFingerprint string
	)
	if *o.tlsCert != "" {
		cert, err = loadFixedCert(*o.tlsCert, *o.tlsKey)
		if err != nil {
			log.Printf("mock-epp-server: %v", err)
			return 1
		}
		if *o.san != "" {
			log.Printf("mock-epp-server: warning: --san is ignored with --tls-cert")
		}
		if *o.caFile != "" {
			log.Printf("mock-epp-server: warning: --ca-file is ignored with --tls-cert (no generated CA, nothing written)")
		}
	} else {
		cert, caPEM, err = generateCAAndLeaf(splitSANs(*o.san))
		if err != nil {
			log.Printf("mock-epp-server: generate cert: %v", err)
			return 1
		}
		sum := sha256.Sum256(caPEMDER(caPEM))
		caFingerprint = fmt.Sprintf("%x", sum)
		if *o.caFile != "" {
			if werr := os.WriteFile(*o.caFile, caPEM, 0o644); werr != nil { //nolint:gosec // CA certificate is public
				log.Printf("mock-epp-server: write -ca-file: %v", werr)
				return 1
			}
		}
	}

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		// No ClientAuth — any EPP client can connect without credentials.
	}

	// Bind every listener BEFORE opening the --record file so a bind failure can never leave a recording behind.
	ln, err := tls.Listen("tcp", *o.addr, tlsCfg)
	if err != nil {
		log.Printf("mock-epp-server: listen %s: %v", *o.addr, err)
		return 1
	}
	defer ln.Close() //nolint:errcheck // best-effort close in defer; server shutdown, see CONVENTIONS.md §3

	var admLn net.Listener
	if *o.adminAddr != "" {
		admLn, err = admin.Listen(*o.adminAddr, *o.adminToken)
		if err != nil {
			log.Printf("mock-epp-server: admin: %v", err)
			return 1
		}
		defer func() {
			if admLn != nil { // nil once admin.Serve owns the listener
				_ = admLn.Close() //nolint:errcheck // best-effort close in defer; admin listener teardown
			}
		}()
	}

	rw, finishRec, err := openRecorder(*o.recordPath, *o.redactLevel, start, os.Stderr)
	if err != nil {
		log.Printf("mock-epp-server: %v", err)
		return 1
	}
	fail := func(format string, a ...any) int {
		discardRecorder(*o.recordPath, finishRec)
		log.Printf(format, a...)
		return 1
	}

	cfg := eppsim.Config{Version: version, Profile: faultProf, RegistryProfile: *o.regProfile, TransferWindowExplicit: transferWindowExplicit(given), MaxFrame: *o.maxFrame, Limits: limits,
		Mode: m, Auth: auth, StrictServices: *o.strictServices,
		ClockStart: start, RandSeed: seed, StateScope: scope, DeleteGrace: *o.deleteGrace,
		RGP: *o.rgp, RGPRedemption: *o.rgpRedemption, RGPPendingDelete: *o.rgpPendingDelete, RGPPendingRestore: *o.rgpPendingRestore,
		ClockMode: cm, TransferWindow: *o.transferWindow, PollPiggyback: *o.pollPiggyback, Seed: sd, Fixtures: fx,
		Replay: rec, ReplaySource: *o.replayPath, ReplayStrict: *o.replayStrict, Record: rw}
	o.life.apply(&cfg)
	o.xsd.apply(&cfg)
	cfg.XSDValidator = xsdVal
	if userProf != nil {
		cfg.RegistryProfile = ""
		cfg.UserProfile = userProf
		cfg.Explicit = explicitSettings(given)
	}
	if *o.life.lifecycleDefaults {
		cfg.Explicit = explicitSettings(given)
		cfg.ExplicitSource = explicitSources(given)
	}
	srv, err := eppsim.NewServer(cfg)
	if err != nil {
		if errors.Is(err, eppsim.ErrQuarantineConflict) {
			discardRecorder(*o.recordPath, finishRec)
			log.Printf("mock-epp-server: %v", err)
			return 2 // new input: a usage-class startup error
		}
		if userProf != nil && errors.Is(err, eppsim.ErrGraceNeedsRGP) {
			return fail("mock-epp-server: %s: %v", *o.profileFile, err)
		}
		return fail("mock-epp-server: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("mock-epp-server listening on %s (TLS, no client auth)", *o.addr)
	unannounce, err := healthprobe.Announce("epp", ln.Addr().String())
	if err != nil {
		log.Printf("mock-epp-server: warning: %v; healthcheck falls back to $EPP_MOCK_ADDR", err)
	}
	defer unannounce()
	log.Printf("mock-epp-server: %s", modeBanner(m, explicit))
	log.Printf("mock-epp-server: version=%s", version)
	if userProf != nil {
		log.Printf("mock-epp-server: %s", userProfileBanner(srv.ProfileInfo(), *o.profileFile))
		if cl := userProf.TemplatedClasses(); len(cl) > 0 {
			log.Printf("mock-epp-server: poll templates: unverified wording (classes: %s)", strings.Join(cl, ","))
		}
	} else {
		log.Printf("mock-epp-server: %s", profileBanner(srv.ProfileInfo()))
	}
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
	log.Printf("mock-epp-server: strict-services=%t", *o.strictServices)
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
	if *o.deleteGrace != 0 {
		graceSrc = "pendingDelete, purged on the virtual clock"
	}
	log.Printf("mock-epp-server: delete-grace=%s (%s)", store.FormatDuration(*o.deleteGrace), graceSrc)
	log.Printf("mock-epp-server: rgp=%t (redemption=%s pending-delete=%s pending-restore=%s)", *o.rgp, store.FormatDuration(*o.rgpRedemption), store.FormatDuration(*o.rgpPendingDelete), store.FormatDuration(*o.rgpPendingRestore))
	log.Printf("mock-epp-server: grace=%t (add=%s renew=%s autorenew=%s transfer=%s) exdate-mode=%q transfer-lock=%s contact-transfer=%t poll-events=%q host-attr=%t restore-mode=%q poll-format=%q",
		*o.life.grace, store.FormatDuration(*o.life.addGrace), store.FormatDuration(*o.life.renewGrace), store.FormatDuration(*o.life.autoRenewGrace), store.FormatDuration(*o.life.transferGrace), *o.life.exdateMode, store.FormatDuration(*o.life.transferLock), *o.life.contactTransfer, *o.life.pollEvents, *o.life.hostAttr, restoreModeLabel(*o.life.restoreMode), pollFormatLabel(*o.life.pollFormat))
	for _, ls := range srv.LifecycleSources() {
		log.Printf("mock-epp-server: lifecycle: %s=%s (%s)", ls.Setting, ls.Value, ls.Source)
	}
	if iv := *o.life.contactCleanupInterval; iv != 0 {
		src := "flag"
		if !given["contact-cleanup-interval"] {
			src = "env"
		}
		log.Printf("mock-epp-server: contact-cleanup-interval=%s (%s)", store.FormatDuration(iv), src)
	}
	if q := *o.life.quarantine; q != 0 {
		src := "flag"
		if !given["quarantine"] {
			src = "env"
		}
		log.Printf("mock-epp-server: quarantine=%s (%s)", store.FormatDuration(q), src)
	}
	if pa := *o.life.pendingActions; pa != "" {
		src := "flag"
		if !given["pending-actions"] {
			src = "env"
		}
		log.Printf("mock-epp-server: pending-actions=%q (%s)", pa, src)
	}
	if *o.life.pollEventPanData {
		log.Printf("mock-epp-server: poll-event-pandata=true (domain:panData on registry event messages)")
	}
	log.Printf("mock-epp-server: max-ds-records=%d", *o.maxDSRecords)
	windowSrc := "pending transfers auto-approve on the virtual clock"
	if *o.transferWindow == 0 {
		windowSrc = "auto-approval disabled"
	}
	log.Printf("mock-epp-server: transfer-window=%s (%s)", *o.transferWindow, windowSrc)
	log.Printf("mock-epp-server: poll-piggyback=%t", *o.pollPiggyback)
	if *o.xsd.validateResponses {
		log.Printf("mock-epp-server: validate-responses=true (%s) include-replay=%t (%s)", xsdSource(given, "validate-responses", envValidateResponses), *o.xsd.includeReplay, xsdSource(given, "validate-responses-include-replay", envValidateResponsesPlay))
	}
	if m, err := eppsim.ParseValidateMode(*o.xsd.validateRequests); err == nil && m != eppsim.ValidateOff {
		log.Printf("mock-epp-server: validate-requests=%s (%s)", m, xsdSource(given, "validate-requests", envValidateRequests))
	}
	if dir := *o.xsd.xsdDir; dir != "" {
		log.Printf("mock-epp-server: xsd-dir=%s (%s) namespaces=%d", dir, xsdSource(given, "xsd-dir", envXSDDir), len(xsdVal.Namespaces()))
		if !*o.xsd.validateResponses && *o.xsd.validateRequests != "warn" && *o.xsd.validateRequests != "reject" {
			log.Printf("mock-epp-server: xsd-dir has no effect without a validation option")
		}
	}
	log.Printf("mock-epp-server: max frame payload %d bytes", *o.maxFrame)

	idle := "disabled"
	if limits.IdleTimeout > 0 {
		idle = limits.IdleTimeout.String()
	}
	log.Printf("mock-epp-server: idle timeout %s", idle)
	log.Printf("mock-epp-server: max sessions %d, max check names %d, max objects %d, max queue %d",
		limits.MaxSessions, limits.MaxCheckNames, limits.MaxObjects, limits.MaxQueue)

	if sd != nil {
		src := *o.seedPath
		if *o.seedYAML != "" {
			src = "inline"
		}
		log.Printf("mock-epp-server: seed=%s (%s)", src, sd.Counts())
	}
	if fx != nil {
		for _, l := range fixtureListing(*o.fixturesPath, fx, fxWarns) {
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
		log.Printf("mock-epp-server: record=%s (self-tap, redact=%s)", *o.recordPath, *o.redactLevel)
	}
	if caFingerprint != "" {
		log.Printf("mock-epp-server: ca fingerprint sha256=%s", caFingerprint)
	}
	if *o.adminAddr != "" {
		adm := admin.Serve(admLn, srv, admin.Options{Token: *o.adminToken, CAPEM: caPEM, MetricsHandler: promreg.NewHandler(srv.Snapshot)})
		admLn = nil
		tokenNote := "no token"
		if *o.adminToken != "" {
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
		log.Printf("mock-epp-server: serve: %v", err) // log and return: no fatal exit after defers (gocritic exitAfterDefer)
	}
	if finishRec != nil {
		line, err := finishRec()
		if err != nil {
			log.Printf("mock-epp-server: %v", err)
		}
		log.Printf("mock-epp-server: %s", line)
	}
	return 0
}

// caPEMDER returns the DER bytes of the first PEM block (nil when absent).
func caPEMDER(p []byte) []byte {
	b, _ := pem.Decode(p)
	if b == nil {
		return nil
	}
	return b.Bytes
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

// restoreModeLabel names the effective restore mode for the startup log; empty means the report default.
func restoreModeLabel(s string) string {
	if s == "" {
		return string(store.RestoreModeReport)
	}
	return s
}

// pollFormatLabel names the effective poll format for the startup log; empty means the generic default.
func pollFormatLabel(s string) string {
	if s == "" {
		return "generic"
	}
	return s
}
