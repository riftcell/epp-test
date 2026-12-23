package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/adminhttp"
	"github.com/riftcell/epp-test/internal/rrisim"
	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/pkg/mock/rri"
)

const (
	envMode          = "RRI_MOCK_MODE"
	envProfile       = "RRI_MOCK_PROFILE"
	envSeedFile      = "RRI_MOCK_SEED"
	envSeedYAML      = "RRI_MOCK_SEED_YAML"
	envClockStart    = "RRI_MOCK_CLOCK_START"
	envClock         = "RRI_MOCK_CLOCK"
	envRedemption    = "RRI_MOCK_RGP_REDEMPTION"
	envFailedWindow  = "RRI_MOCK_FAILED_WINDOW"
	envFailingNS     = "RRI_MOCK_FAILING_NS"
	envFailingDomain = "RRI_MOCK_FAILING_DOMAIN"
	envUsers         = "RRI_MOCK_USERS"
	envAdminAddr     = "RRI_MOCK_ADMIN_ADDR"
	envAdminToken    = "RRI_MOCK_ADMIN_TOKEN"
	envFaultMismatch = "RRI_MOCK_FAULT_MISMATCH"

	modeScripted = "scripted"
	modeStateful = "stateful"

	adminShutdownTimeout = 3 * time.Second
)

// userList is a repeatable --user flag.
type userList []string

func (u *userList) String() string     { return strings.Join(*u, ",") }
func (u *userList) Set(v string) error { *u = append(*u, v); return nil }

// statefulInputs holds the raw flag and env values of the stateful-only inputs.
type statefulInputs struct {
	profile, seedFile, seedYAML       string
	clockStart, clock                 string
	redemption, failedWindow          string
	failingNS, failingDomain          string
	users                             []string
	adminAddr, adminToken, listenAddr string
}

// statefulOptions is the validated configuration for serveStateful.
type statefulOptions struct {
	cfg          rri.StatefulConfig
	adminAddr    string
	adminToken   string
	lifecycleLog []string
}

// parseCSV splits a comma list, trimming blanks and dropping empty items.
func parseCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseUsers parses ID:MD5HEX specs into a regacc -> md5 hex map.
func parseUsers(list []string) (map[string]string, error) {
	if len(list) == 0 {
		return nil, nil //nolint:nilnil // a nil map means no users configured
	}
	m := make(map[string]string, len(list))
	for _, spec := range list {
		id, pw, ok := strings.Cut(strings.TrimSpace(spec), ":")
		id, pw = strings.TrimSpace(id), strings.ToLower(strings.TrimSpace(pw))
		if !ok || id == "" {
			return nil, errors.New("invalid user spec: want ID:MD5HEX")
		}
		if b, err := hex.DecodeString(pw); err != nil || len(b) != 16 {
			return nil, fmt.Errorf("invalid user spec for %q: password must be 32 hex characters (md5)", id)
		}
		m[id] = pw
	}
	return m, nil
}

// parseStatefulClock resolves the virtual clock start and whether the clock runs.
func parseStatefulClock(start, mode string, now func() time.Time) (time.Time, bool, error) {
	var running bool
	switch mode {
	case "", "frozen":
	case "running":
		running = true
	default:
		return time.Time{}, false, fmt.Errorf("invalid --clock %q: want frozen or running", mode)
	}
	if start == "" {
		return now().UTC().Truncate(time.Second), running, nil
	}
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("invalid --clock-start %q: must be RFC 3339 such as 2026-01-15T10:00:00Z", start)
	}
	return t.UTC(), running, nil
}

// decodeInlineOrBase64 returns v as inline YAML, or base64-decoded when it has no ':', newline, '{' or space.
func decodeInlineOrBase64(v string) ([]byte, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if strings.ContainsAny(v, ":\n{ ") {
		return []byte(v), nil
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		var err2 error
		if b, err2 = base64.RawStdEncoding.DecodeString(v); err2 != nil {
			return nil, errors.New("seed yaml: value is neither inline YAML nor valid base64")
		}
	}
	return b, nil
}

// resolveSeedYAML loads seed YAML from a file or an inline/base64 value; both set is an error.
func resolveSeedYAML(file, inline string) ([]byte, error) {
	if file != "" && strings.TrimSpace(inline) != "" {
		return nil, errors.New("--seed-file and --seed-yaml are mutually exclusive")
	}
	if file != "" {
		b, err := os.ReadFile(file) //nolint:gosec // operator-supplied seed path
		if err != nil {
			return nil, fmt.Errorf("read seed file: %w", err)
		}
		return b, nil
	}
	return decodeInlineOrBase64(inline)
}

// parseLifecycle parses a non-negative duration; "" yields 0 (use preset or default).
func parseLifecycle(name, v string) (time.Duration, error) {
	if v == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid --%s %q: want a non-negative duration such as 24h", name, v)
	}
	return d, nil
}

// buildStatefulOptions validates every stateful input. isSet reports whether a flag was set explicitly.
func buildStatefulOptions(in statefulInputs, profile fault.FaultProfile, maxFrame int, seed uint64, isSet func(string) bool) (statefulOptions, error) {
	var o statefulOptions
	if in.profile != "" && in.profile != "generic" && in.profile != "denic-test" {
		return o, fmt.Errorf("unknown --profile %q (want generic or denic-test)", in.profile)
	}
	red, err := parseLifecycle("rgp-redemption", in.redemption)
	if err != nil {
		return o, err
	}
	fw, err := parseLifecycle("failed-window", in.failedWindow)
	if err != nil {
		return o, err
	}
	start, running, err := parseStatefulClock(in.clockStart, in.clock, time.Now)
	if err != nil {
		return o, err
	}
	users, err := parseUsers(in.users)
	if err != nil {
		return o, err
	}
	seedYAML, err := resolveSeedYAML(in.seedFile, in.seedYAML)
	if err != nil {
		return o, err
	}
	if in.adminAddr != "" {
		if err := adminhttp.ValidateBind(in.adminAddr, in.adminToken, envAdminToken); err != nil {
			return o, err //nolint:wrapcheck // self-describing
		}
		if in.adminAddr == in.listenAddr {
			return o, errors.New("--admin-addr must differ from --addr")
		}
	} else if in.adminToken != "" {
		log.Printf("mock-rri-server: warning: --admin-token is set but --admin-addr is not; no admin listener")
	}
	o.cfg = rri.StatefulConfig{
		Preset: in.profile, ClockStart: start, RunningClock: running,
		Redemption: red, FailedWindow: fw,
		FailingNameservers: parseCSV(in.failingNS), FailingDomains: parseCSV(in.failingDomain),
		Users: users, SeedYAML: seedYAML, FaultProfile: profile, MaxFrame: maxFrame, RandSeed: seed,
	}
	o.adminAddr, o.adminToken = in.adminAddr, in.adminToken

	src := func(flagName, env string, preset bool, def time.Duration, explicit time.Duration, presetVal time.Duration) string {
		switch {
		case isSet(flagName):
			return fmt.Sprintf("%v (source: flag)", explicit)
		case envTrim(env) != "":
			return fmt.Sprintf("%v (source: env)", explicit)
		case preset:
			return fmt.Sprintf("%v (source: preset %s)", presetVal, in.profile)
		}
		return fmt.Sprintf("%v (source: default)", def)
	}
	denic := in.profile == "denic-test"
	o.lifecycleLog = []string{
		"redemption " + src("rgp-redemption", envRedemption, denic, rrisim.DefaultRedemption, red, 24*time.Hour),
		"failed window " + src("failed-window", envFailedWindow, denic, rrisim.DefaultFailedWindow, fw, 24*time.Hour),
	}
	return o, nil
}

// serveStateful runs the stateful registry on ln until ctx is cancelled and returns the process exit code.
func serveStateful(ctx context.Context, ln net.Listener, o statefulOptions) int {
	o.cfg.Logf = log.Printf
	srv, err := rri.NewStateful(o.cfg)
	if err != nil {
		log.Printf("mock-rri-server: %v", err)
		return 2
	}
	log.Printf("mock-rri-server: mode stateful (documentation-based, not OT&E-verified)")
	for _, l := range o.lifecycleLog {
		log.Printf("mock-rri-server: %s", l)
	}
	var adm *rri.AdminServer
	if o.adminAddr != "" {
		adm, err = srv.ServeAdmin(o.adminAddr, o.adminToken) //nolint:contextcheck // binding the listener takes no context; the admin server is stopped via Shutdown below
		if err != nil {
			log.Printf("mock-rri-server: %v", err)
			return 2
		}
		log.Printf("mock-rri-server: admin listening on %s", adm.Addr())
	}
	go func() {
		<-ctx.Done()
		log.Printf("mock-rri-server: shutting down")
	}()
	code := 0
	if err := srv.Serve(ctx, ln); err != nil {
		log.Printf("mock-rri-server: %v", err)
		code = 1
	}
	if adm != nil {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), adminShutdownTimeout) // ctx is already cancelled here
		_ = adm.Shutdown(sctx)                                                                //nolint:errcheck // best-effort admin shutdown
		cancel()
	}
	return code
}

// warnStatefulOnly logs one warning per stateful-only input given in scripted mode.
func warnStatefulOnly() {
	flagEnv := map[string]string{
		"profile": envProfile, "seed-file": envSeedFile, "seed-yaml": envSeedYAML,
		"clock-start": envClockStart, "clock": envClock, "rgp-redemption": envRedemption,
		"failed-window": envFailedWindow, "failing-ns": envFailingNS, "failing-domain": envFailingDomain,
		"user": envUsers, "admin-addr": envAdminAddr, "admin-token": envAdminToken,
	}
	given := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, name := range []string{"profile", "seed-file", "seed-yaml", "clock-start", "clock", "rgp-redemption",
		"failed-window", "failing-ns", "failing-domain", "user", "admin-addr", "admin-token"} {
		if given[name] || envTrim(flagEnv[name]) != "" {
			log.Printf("mock-rri-server: warning: --%s only applies with --mode=stateful; ignored", name)
		}
	}
}
