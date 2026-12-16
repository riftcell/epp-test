package eppmock

import (
	"bytes"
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
	containerProfilePath  = "/etc/epp-mock/profile.yaml"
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

// WithProfileFile loads a user-defined registry profile (-profile-file) from the host path;
// it is copied into the container at /etc/epp-mock/profile.yaml. The file is data-only YAML
// and its behavior is user-defined, not verified against any registry. Stateful mode only;
// mutually exclusive with WithProfile and WithProfileFileBytes. A profile that enables
// contact_transfer cannot be switched off by an option; use WithArgs("-contact-transfer=false").
func WithProfileFile(path string) Option {
	return func(o *options) { o.profileFilePath = path; o.require("WithProfileFile") }
}

// WithProfileFileBytes loads a user-defined profile from memory (copied into the container);
// see WithProfileFile for semantics. Mutually exclusive with WithProfileFile and WithProfile.
func WithProfileFileBytes(b []byte) Option {
	return func(o *options) { o.profileFileBytes = append([]byte{}, b...); o.require("WithProfileFileBytes") }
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

// WithSeedBytes loads seed content from memory. The content is copied into the container
// (no host path, no bind mount), so it works with remote Docker daemons, rootless Docker and
// SELinux hosts. The server validates the YAML at startup, so bad content shows up as a
// startup failure. Mutually exclusive with WithSeed.
func WithSeedBytes(b []byte) Option {
	return func(o *options) { o.seedBytes = append([]byte{}, b...); o.require("WithSeedBytes") }
}

// WithFixturesBytes loads fixtures YAML from memory; see WithSeedBytes for how it is delivered.
// Mutually exclusive with WithFixtures.
func WithFixturesBytes(b []byte) Option {
	return func(o *options) { o.fixturesBytes = append([]byte{}, b...); o.require("WithFixturesBytes") }
}

// WithReplayBytes replays a recording from memory; see WithSeedBytes for how it is delivered.
// Mutually exclusive with WithReplay. WithReplayStrict accepts either form.
func WithReplayBytes(b []byte) Option {
	return func(o *options) { o.replayBytes = append([]byte{}, b...); o.require("WithReplayBytes") }
}

// WithReplayStrict makes replay strict (-replay-strict). It requires WithReplay or WithReplayBytes.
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

// WithEnv sets environment variables on the container. Entries that name a setting also
// set by WithArgs or a typed option must carry the same value, otherwise RunEPP returns
// an error wrapping ErrArgConflict; identical values are accepted. Variables that are not
// eppmock settings pass through unchecked. A user-supplied EPP_MOCK_ADMIN_TOKEN is adopted
// by WithAdmin. Later calls override earlier ones per key.
func WithEnv(env map[string]string) Option {
	return func(o *options) {
		if len(env) == 0 {
			return
		}
		if o.env == nil {
			o.env = map[string]string{}
		}
		for k, v := range env {
			o.env[k] = v
		}
	}
}

// ClockMode selects the simulator clock behaviour (--clock).
type ClockMode string

// Clock modes.
const (
	ClockFrozen  ClockMode = "frozen"
	ClockRunning ClockMode = "running"
)

// RGPPeriods are the RGP period lengths for WithRGP. A zero field keeps the server default.
type RGPPeriods struct{ Redemption, PendingDelete, PendingRestore time.Duration }

// WithRGP enables the redemption grace period (--rgp) with optional period lengths.
// Deleting a domain then moves it into redemption instead of removing it; --rgp wins over
// WithDeleteGrace. Lifecycle flags only matter in stateful mode.
func WithRGP(p RGPPeriods) Option {
	return func(o *options) { o.rgp = true; o.rgpPeriods = p; o.require("WithRGP") }
}

// GracePeriods are the RFC 3915 grace period lengths for WithGrace. A zero field keeps the server default
// (add 5d, renew 5d, auto-renew 45d, transfer 5d).
type GracePeriods struct{ Add, Renew, AutoRenew, Transfer time.Duration }

// WithGrace enables the RFC 3915 grace statuses (--grace) with optional period lengths. It needs WithRGP; the
// server rejects --grace without --rgp at startup. Not related to WithDeleteGrace.
func WithGrace(p GracePeriods) Option {
	return func(o *options) { o.grace = true; o.gracePeriods = p; o.require("WithGrace") }
}

// ExdateMode selects the behaviour when a domain reaches its exDate (--exdate-mode).
type ExdateMode string

// Expiry modes.
const (
	ExdateOff       ExdateMode = "off"
	ExdateAutoRenew ExdateMode = "autorenew"
	ExdateExpire    ExdateMode = "expire"
)

// WithExdateMode sets the expiry behaviour (--exdate-mode).
func WithExdateMode(m ExdateMode) Option {
	return func(o *options) { o.exdateMode = m; o.require("WithExdateMode") }
}

// WithTransferLock rejects transfer requests for d after create or transfer (--transfer-lock); 0 turns it off.
func WithTransferLock(d time.Duration) Option {
	return func(o *options) { o.transferLock = d; o.transferLockSet = true; o.require("WithTransferLock") }
}

// WithContactTransfer enables contact transfer commands (--contact-transfer).
func WithContactTransfer() Option {
	return func(o *options) { o.contactTransfer = true; o.require("WithContactTransfer") }
}

// PollEvent is a class of server-initiated poll message (--poll-events).
type PollEvent string

// Poll event classes.
const (
	PollPurge     PollEvent = "purge"
	PollExpiry    PollEvent = "expiry"
	PollAutoRenew PollEvent = "autorenew"
	PollRestore   PollEvent = "restore"
	PollStatus    PollEvent = "status"
	PollAll       PollEvent = "all"
)

// WithPollEvents enables server-initiated poll messages for the given classes (--poll-events).
func WithPollEvents(classes ...PollEvent) Option {
	return func(o *options) {
		o.pollEvents = append(o.pollEvents, classes...)
		o.require("WithPollEvents")
	}
}

func (o *options) pollEventsValue() string {
	s := make([]string, len(o.pollEvents))
	for i, c := range o.pollEvents {
		s[i] = string(c)
	}
	return strings.Join(s, ",")
}

// WithClock sets the simulator clock mode (--clock): frozen or running.
func WithClock(m ClockMode) Option {
	return func(o *options) { o.clock = m; o.require("WithClock") }
}

// WithTransferWindow sets the pending-transfer auto-approval window (--transfer-window).
// The CLI default is 15s while the Go library default is 0, so WithTransferWindow(0) is
// passed explicitly and disables auto-approval. Only meaningful in stateful mode.
func WithTransferWindow(d time.Duration) Option {
	return func(o *options) { o.transferWindow = d; o.transferWindowSet = true; o.require("WithTransferWindow") }
}

// WithDeleteGrace sets the delay before a deleted domain is purged (--delete-grace).
// WithRGP wins when both are given. Only meaningful in stateful mode.
func WithDeleteGrace(d time.Duration) Option {
	return func(o *options) { o.deleteGrace = d; o.deleteGraceSet = true; o.require("WithDeleteGrace") }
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
	switch o.clock {
	case "", ClockFrozen, ClockRunning:
	default:
		return fmt.Errorf("eppmock: WithClock: unknown clock mode %q", string(o.clock))
	}
	for _, d := range []struct {
		opt string
		v   time.Duration
	}{
		{"WithRGP", o.rgpPeriods.Redemption}, {"WithRGP", o.rgpPeriods.PendingDelete}, {"WithRGP", o.rgpPeriods.PendingRestore},
		{"WithTransferWindow", o.transferWindow}, {"WithDeleteGrace", o.deleteGrace},
		{"WithGrace", o.gracePeriods.Add}, {"WithGrace", o.gracePeriods.Renew}, {"WithGrace", o.gracePeriods.AutoRenew},
		{"WithGrace", o.gracePeriods.Transfer}, {"WithTransferLock", o.transferLock},
	} {
		if d.v < 0 {
			return fmt.Errorf("eppmock: %s: duration must not be negative", d.opt)
		}
	}
	switch o.exdateMode {
	case "", ExdateOff, ExdateAutoRenew, ExdateExpire:
	default:
		return fmt.Errorf("eppmock: WithExdateMode: unknown mode %q", string(o.exdateMode))
	}
	for _, c := range o.pollEvents {
		switch c {
		case PollPurge, PollExpiry, PollAutoRenew, PollRestore, PollStatus, PollAll:
		default:
			return fmt.Errorf("eppmock: WithPollEvents: unknown event class %q", string(c))
		}
	}
	if o.grace && !o.rgp {
		return errors.New("eppmock: WithGrace requires WithRGP")
	}
	if o.profile != "" && o.profile != ProfileGeneric && o.mode == ModeStateless {
		return fmt.Errorf("eppmock: WithProfile(%q) requires WithMode(ModeStateful)", o.profile)
	}
	if o.profileFilePath != "" || o.profileFileBytes != nil {
		if o.profile != "" {
			return fmt.Errorf("%w: WithProfile and WithProfileFile are mutually exclusive", ErrArgConflict)
		}
		if o.mode == ModeStateless {
			return errors.New("eppmock: WithProfileFile requires WithMode(ModeStateful)")
		}
	}
	if o.replayStrict && o.replayPath == "" && o.replayBytes == nil {
		return errors.New("eppmock: WithReplayStrict requires WithReplay")
	}
	for _, f := range []struct {
		path, pathOpt string
		b             []byte
		bytesOpt      string
	}{
		{o.seedPath, "WithSeed", o.seedBytes, "WithSeedBytes"},
		{o.profileFilePath, "WithProfileFile", o.profileFileBytes, "WithProfileFileBytes"},
		{o.fixturesPath, "WithFixtures", o.fixturesBytes, "WithFixturesBytes"},
		{o.replayPath, "WithReplay", o.replayBytes, "WithReplayBytes"},
	} {
		if f.b == nil {
			continue
		}
		if f.path != "" {
			return fmt.Errorf("%w: %s vs %s", ErrArgConflict, f.pathOpt, f.bytesOpt)
		}
		if len(f.b) == 0 {
			return fmt.Errorf("eppmock: %s: content is empty", f.bytesOpt)
		}
	}
	switch o.redact {
	case "", RedactStrict, RedactNames, RedactNone:
	default:
		return fmt.Errorf("eppmock: WithRecord: unknown redact level %q", string(o.redact))
	}
	if o.adminTokenSet && !o.admin {
		return errors.New("eppmock: WithAdminToken requires WithAdmin")
	}
	if o.adminTokenSet && o.adminToken == "" {
		return errors.New("eppmock: WithAdminToken: token is empty")
	}
	for _, f := range []struct{ opt, path string }{
		{"WithSeed", o.seedPath}, {"WithProfileFile", o.profileFilePath}, {"WithFixtures", o.fixturesPath}, {"WithReplay", o.replayPath},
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
	if o.clock != "" {
		a = append(a, "-clock", string(o.clock))
	}
	if o.rgp {
		a = append(a, "-rgp")
		for _, d := range []struct {
			flag string
			v    time.Duration
		}{{"-rgp-redemption", o.rgpPeriods.Redemption}, {"-rgp-pending-delete", o.rgpPeriods.PendingDelete}, {"-rgp-pending-restore", o.rgpPeriods.PendingRestore}} {
			if d.v != 0 {
				a = append(a, d.flag, d.v.String())
			}
		}
	}
	if o.grace {
		a = append(a, "-grace")
		for _, d := range []struct {
			flag string
			v    time.Duration
		}{{"-add-grace", o.gracePeriods.Add}, {"-renew-grace", o.gracePeriods.Renew}, {"-autorenew-grace", o.gracePeriods.AutoRenew}, {"-transfer-grace", o.gracePeriods.Transfer}} {
			if d.v != 0 {
				a = append(a, d.flag, d.v.String())
			}
		}
	}
	if o.exdateMode != "" {
		a = append(a, "-exdate-mode", string(o.exdateMode))
	}
	if o.transferLockSet {
		a = append(a, "-transfer-lock", o.transferLock.String())
	}
	if o.contactTransfer {
		a = append(a, "-contact-transfer")
	}
	if len(o.pollEvents) > 0 {
		a = append(a, "-poll-events", o.pollEventsValue())
	}
	if o.transferWindowSet {
		a = append(a, "-transfer-window", o.transferWindow.String())
	}
	if o.deleteGraceSet {
		a = append(a, "-delete-grace", o.deleteGrace.String())
	}
	if o.profileFilePath != "" || o.profileFileBytes != nil {
		a = append(a, "-profile-file", containerProfilePath)
	}
	if o.seedPath != "" || o.seedBytes != nil {
		a = append(a, "-seed", containerSeedPath)
	}
	if o.fixturesPath != "" || o.fixturesBytes != nil {
		a = append(a, "-fixtures", containerFixturesPath)
	}
	if o.replayPath != "" || o.replayBytes != nil {
		a = append(a, "-replay", containerReplayPath)
	}
	if o.replayStrict {
		a = append(a, "-replay-strict")
	}
	if o.record {
		a = append(a, "-record", containerRecordPath, "-redact", string(o.redact))
	}
	if o.admin {
		a = append(a, "-admin-addr", adminListen)
	}
	if len(o.san) > 0 {
		a = append(a, "-san", strings.Join(o.san, ","))
	}
	return append(a, o.args...)
}

// typedValue is the value a typed option passes for one server flag.
type typedValue struct{ option, value string }

// typedValues maps each server flag set by a typed option to that option's name and
// the exact value eppArgs (or the environment) hands the server.
func (o *options) typedValues() map[string]typedValue {
	m := map[string]typedValue{}
	set := func(cond bool, flag, opt, val string) {
		if cond {
			m[flag] = typedValue{opt, val}
		}
	}
	set(o.mode != "", "mode", "WithMode", string(o.mode))
	set(o.profile != "", "profile", "WithProfile", o.profile)
	set(o.stateScope != "", "state-scope", "WithStateScope", string(o.stateScope))
	set(o.clockStartSet, "clock-start", "WithClockStart", o.clockStart.UTC().Format(time.RFC3339))
	set(o.clock != "", "clock", "WithClock", string(o.clock))
	set(o.rgp, "rgp", "WithRGP", "true")
	set(o.rgpPeriods.Redemption != 0, "rgp-redemption", "WithRGP", o.rgpPeriods.Redemption.String())
	set(o.rgpPeriods.PendingDelete != 0, "rgp-pending-delete", "WithRGP", o.rgpPeriods.PendingDelete.String())
	set(o.rgpPeriods.PendingRestore != 0, "rgp-pending-restore", "WithRGP", o.rgpPeriods.PendingRestore.String())
	set(o.grace, "grace", "WithGrace", "true")
	set(o.gracePeriods.Add != 0, "add-grace", "WithGrace", o.gracePeriods.Add.String())
	set(o.gracePeriods.Renew != 0, "renew-grace", "WithGrace", o.gracePeriods.Renew.String())
	set(o.gracePeriods.AutoRenew != 0, "autorenew-grace", "WithGrace", o.gracePeriods.AutoRenew.String())
	set(o.gracePeriods.Transfer != 0, "transfer-grace", "WithGrace", o.gracePeriods.Transfer.String())
	set(o.exdateMode != "", "exdate-mode", "WithExdateMode", string(o.exdateMode))
	set(o.transferLockSet, "transfer-lock", "WithTransferLock", o.transferLock.String())
	set(o.contactTransfer, "contact-transfer", "WithContactTransfer", "true")
	set(len(o.pollEvents) > 0, "poll-events", "WithPollEvents", o.pollEventsValue())
	set(o.transferWindowSet, "transfer-window", "WithTransferWindow", o.transferWindow.String())
	set(o.deleteGraceSet, "delete-grace", "WithDeleteGrace", o.deleteGrace.String())
	set(o.profileFilePath != "", "profile-file", "WithProfileFile", containerProfilePath)
	set(o.profileFileBytes != nil, "profile-file", "WithProfileFileBytes", containerProfilePath)
	set(o.seedPath != "", "seed", "WithSeed", containerSeedPath)
	set(o.seedBytes != nil, "seed", "WithSeedBytes", containerSeedPath)
	set(o.fixturesPath != "", "fixtures", "WithFixtures", containerFixturesPath)
	set(o.fixturesBytes != nil, "fixtures", "WithFixturesBytes", containerFixturesPath)
	set(o.replayPath != "", "replay", "WithReplay", containerReplayPath)
	set(o.replayBytes != nil, "replay", "WithReplayBytes", containerReplayPath)
	set(o.replayStrict, "replay-strict", "WithReplayStrict", "true")
	set(o.record, "record", "WithRecord", containerRecordPath)
	set(o.record, "redact", "WithRecord", string(o.redact))
	set(o.admin, "admin-addr", "WithAdmin", adminListen)
	set(o.adminTokenSet, "admin-token", "WithAdminToken", o.adminToken)
	set(len(o.san) > 0, "san", "WithSAN", strings.Join(o.san, ","))
	return m
}

func (o *options) containerFiles() []testcontainers.ContainerFile {
	var files []testcontainers.ContainerFile
	for _, f := range []struct{ host, ctr string }{
		{o.profileFilePath, containerProfilePath},
		{o.seedPath, containerSeedPath},
		{o.fixturesPath, containerFixturesPath},
		{o.replayPath, containerReplayPath},
	} {
		if f.host != "" {
			files = append(files, testcontainers.ContainerFile{HostFilePath: f.host, ContainerFilePath: f.ctr, FileMode: 0o644})
		}
	}
	// Readers are single-use, so they are built here on every call and never stored in options.
	for _, f := range []struct {
		b   []byte
		ctr string
	}{
		{o.profileFileBytes, containerProfilePath},
		{o.seedBytes, containerSeedPath},
		{o.fixturesBytes, containerFixturesPath},
		{o.replayBytes, containerReplayPath},
	} {
		if f.b != nil {
			files = append(files, testcontainers.ContainerFile{Reader: bytes.NewReader(f.b), ContainerFilePath: f.ctr, FileMode: 0o644})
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

// checkConflicts compares, per setting, the WithEnv, WithArgs and typed-option values.
// Identical values (after normalization) are accepted; differing values return ErrArgConflict.
func (o *options) checkConflicts() error {
	args := parseArgs(o.args)
	typed := o.typedValues()
	if _, ok := args["admin-token"]; ok && o.admin && !o.adminTokenSet {
		return fmt.Errorf("%w: WithArgs -admin-token vs WithAdmin: use WithAdminToken or WithEnv instead", ErrArgConflict)
	}
	for _, s := range settings {
		var srcs []source
		if s.env != "" {
			if v, ok := o.env[s.env]; ok {
				srcs = append(srcs, source{s.env + " (WithEnv)", v})
			}
		}
		if s.flag != "-" {
			if a, ok := args[s.flag]; ok {
				srcs = append(srcs, a)
			}
			if tv, ok := typed[s.flag]; ok {
				srcs = append(srcs, source{tv.option, tv.value})
			}
		}
		if err := conflictBetween(s.kind, srcs); err != nil {
			return err
		}
	}
	return nil
}

// mergedEnv returns the container environment: WithEnv entries plus the admin token when admin is on.
func (o *options) mergedEnv() map[string]string {
	m := make(map[string]string, len(o.env)+1)
	for k, v := range o.env {
		m[k] = v
	}
	if o.admin {
		m[adminTokenEnv] = o.adminToken
	}
	return m
}

// resolveAdminToken picks the admin token: a WithAdminToken value, else a token the caller
// put in WithEnv (adopted, never replaced), else a fresh random one.
func (o *options) resolveAdminToken() error {
	if !o.admin || o.adminTokenSet {
		return nil
	}
	if t := o.env[adminTokenEnv]; t != "" {
		o.adminToken = t
		return nil
	}
	tok, err := newToken()
	if err != nil {
		return err
	}
	o.adminToken = tok
	return nil
}
