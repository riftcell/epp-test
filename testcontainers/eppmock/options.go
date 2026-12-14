package eppmock

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/testcontainers/testcontainers-go"
)

// Mode selects the simulator mode (--mode).
type Mode string

// Simulator modes.
const (
	ModeStateful  Mode = "stateful"
	ModeStateless Mode = "stateless"
)

// StateScope selects registry sharing across connections (--state-scope).
type StateScope string

// State scopes.
const (
	ScopeGlobal     StateScope = "global"
	ScopeRegistrar  StateScope = "registrar"
	ScopeConnection StateScope = "connection"
)

// Registry profile names accepted by WithProfile (--profile); named profiles are documentation-based, not OT&E-verified.
const (
	ProfileGeneric   = "generic"
	ProfileNicat     = "nicat"
	ProfileInternetX = "internetx"
	ProfileEURid     = "eurid"
)

const (
	// AdminPort is the container port of the opt-in admin HTTP listener enabled by WithAdmin.
	AdminPort = "7702/tcp"

	adminListen   = "0.0.0.0:7702"
	adminTokenEnv = "EPP_MOCK_ADMIN_TOKEN"

	containerSeedPath     = "/etc/epp-mock/seed.yaml"
	containerFixturesPath = "/etc/epp-mock/fixtures.yaml"
	containerReplayPath   = "/etc/epp-mock/replay.yaml"
)

// ErrArgConflict is returned when WithArgs sets a flag that a typed option also sets.
var ErrArgConflict = errors.New("eppmock: conflicting options")

// ErrEPPOnly is returned by RunRRI when an EPP-only option is used.
var ErrEPPOnly = errors.New("eppmock: option applies to the EPP server only")

// WithMode sets the simulator mode (-mode).
func WithMode(m Mode) Option {
	return func(o *options) { o.mode = m; o.require("WithMode") }
}

// WithProfile selects a registry profile (-profile). Named profiles need stateful mode.
func WithProfile(name string) Option {
	return func(o *options) { o.profile = name; o.require("WithProfile") }
}

// WithSeed loads a seed file from the host path; it is copied into the container.
func WithSeed(path string) Option {
	return func(o *options) { o.seedPath = path; o.require("WithSeed") }
}

// WithFixtures loads one fixtures YAML file from the host path; it is copied into the container.
func WithFixtures(path string) Option {
	return func(o *options) { o.fixturesPath = path; o.require("WithFixtures") }
}

// WithReplay replays a recording file from the host path; it is copied into the container.
func WithReplay(path string) Option {
	return func(o *options) { o.replayPath = path; o.require("WithReplay") }
}

// WithReplayStrict makes replay strict (-replay-strict). It requires WithReplay.
func WithReplayStrict() Option {
	return func(o *options) { o.replayStrict = true; o.require("WithReplayStrict") }
}

// WithClockStart sets the simulated clock start (-clock-start, RFC 3339 UTC).
func WithClockStart(t time.Time) Option {
	return func(o *options) { o.clockStart = t; o.clockStartSet = true; o.require("WithClockStart") }
}

// WithStateScope sets how registry state is shared across connections (-state-scope).
func WithStateScope(s StateScope) Option {
	return func(o *options) { o.stateScope = s; o.require("WithStateScope") }
}

// WithAdmin enables the admin HTTP listener on AdminPort.
func WithAdmin() Option {
	return func(o *options) { o.admin = true; o.require("WithAdmin") }
}

// WithAdminToken sets a fixed admin token instead of a random one. It requires WithAdmin.
func WithAdminToken(token string) Option {
	return func(o *options) { o.adminToken = token; o.adminTokenSet = true; o.require("WithAdminToken") }
}

// require records the name of a v1.3 option once, in call order, for the image version gate.
func (o *options) require(name string) {
	for _, r := range o.requires {
		if r == name {
			return
		}
	}
	o.requires = append(o.requires, name)
}

func checkFile(opt, path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("eppmock: %s: %w", opt, err)
	}
	if fi.IsDir() {
		return fmt.Errorf("eppmock: %s: %s is a directory, want a YAML file", opt, path)
	}
	return nil
}

// validateEPP checks enum values, option combinations and file paths before anything starts.
func (o *options) validateEPP() error {
	switch o.mode {
	case "", ModeStateful, ModeStateless:
	default:
		return fmt.Errorf("eppmock: WithMode: unknown mode %q", string(o.mode))
	}
	switch o.profile {
	case "", ProfileGeneric, ProfileNicat, ProfileInternetX, ProfileEURid:
	default:
		return fmt.Errorf("eppmock: WithProfile: unknown profile %q", o.profile)
	}
	switch o.stateScope {
	case "", ScopeGlobal, ScopeRegistrar, ScopeConnection:
	default:
		return fmt.Errorf("eppmock: WithStateScope: unknown state scope %q", string(o.stateScope))
	}
	if o.profile != "" && o.profile != ProfileGeneric && o.mode == ModeStateless {
		return fmt.Errorf("eppmock: WithProfile(%q) requires WithMode(ModeStateful)", o.profile)
	}
	if o.replayStrict && o.replayPath == "" {
		return errors.New("eppmock: WithReplayStrict requires WithReplay")
	}
	if o.adminTokenSet && !o.admin {
		return errors.New("eppmock: WithAdminToken requires WithAdmin")
	}
	if o.adminTokenSet && o.adminToken == "" {
		return errors.New("eppmock: WithAdminToken: token is empty")
	}
	for _, f := range []struct{ opt, path string }{
		{"WithSeed", o.seedPath}, {"WithFixtures", o.fixturesPath}, {"WithReplay", o.replayPath},
	} {
		if f.path == "" {
			continue
		}
		if err := checkFile(f.opt, f.path); err != nil {
			return err
		}
	}
	return nil
}

// eppArgs builds the server command line. The admin token is never passed as a flag
// (it would be visible in process lists); it travels in the environment instead.
func (o *options) eppArgs() []string {
	var a []string
	if o.mode != "" {
		a = append(a, "-mode", string(o.mode))
	}
	if o.profile != "" {
		a = append(a, "-profile", o.profile)
	}
	if o.stateScope != "" {
		a = append(a, "-state-scope", string(o.stateScope))
	}
	if o.clockStartSet {
		a = append(a, "-clock-start", o.clockStart.UTC().Format(time.RFC3339))
	}
	if o.seedPath != "" {
		a = append(a, "-seed", containerSeedPath)
	}
	if o.fixturesPath != "" {
		a = append(a, "-fixtures", containerFixturesPath)
	}
	if o.replayPath != "" {
		a = append(a, "-replay", containerReplayPath)
	}
	if o.replayStrict {
		a = append(a, "-replay-strict")
	}
	if o.admin {
		a = append(a, "-admin-addr", adminListen)
	}
	if len(o.san) > 0 {
		a = append(a, "-san", strings.Join(o.san, ","))
	}
	return append(a, o.args...)
}

// ownedFlags maps each server flag set by a typed option to that option's name.
func (o *options) ownedFlags() map[string]string {
	m := map[string]string{}
	set := func(cond bool, flag, opt string) {
		if cond {
			m[flag] = opt
		}
	}
	set(o.mode != "", "mode", "WithMode")
	set(o.profile != "", "profile", "WithProfile")
	set(o.stateScope != "", "state-scope", "WithStateScope")
	set(o.clockStartSet, "clock-start", "WithClockStart")
	set(o.seedPath != "", "seed", "WithSeed")
	set(o.fixturesPath != "", "fixtures", "WithFixtures")
	set(o.replayPath != "", "replay", "WithReplay")
	set(o.replayStrict, "replay-strict", "WithReplayStrict")
	set(o.admin, "admin-addr", "WithAdmin")
	set(o.admin, "admin-token", "WithAdmin")
	set(len(o.san) > 0, "san", "WithSAN")
	return m
}

// checkArgConflicts returns ErrArgConflict when args set a flag that owned says a typed option sets.
func checkArgConflicts(args []string, owned map[string]string) error {
	for _, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if i := strings.Index(name, "="); i >= 0 {
			name = name[:i]
		}
		if opt, ok := owned[name]; ok {
			return fmt.Errorf("%w: WithArgs sets -%s, which %s also sets", ErrArgConflict, name, opt)
		}
	}
	return nil
}

func (o *options) containerFiles() []testcontainers.ContainerFile {
	var files []testcontainers.ContainerFile
	for _, f := range []struct{ host, ctr string }{
		{o.seedPath, containerSeedPath},
		{o.fixturesPath, containerFixturesPath},
		{o.replayPath, containerReplayPath},
	} {
		if f.host != "" {
			files = append(files, testcontainers.ContainerFile{HostFilePath: f.host, ContainerFilePath: f.ctr, FileMode: 0o644})
		}
	}
	return files
}

// rriUnsupported returns the first v1.3 option in use, which RunRRI cannot honour, or "".
func (o *options) rriUnsupported() string {
	if len(o.requires) > 0 {
		return o.requires[0]
	}
	return ""
}

// checkConflicts runs checkArgConflicts for the options' own WithArgs values.
func (o *options) checkConflicts() error {
	return checkArgConflicts(o.args, o.ownedFlags())
}
