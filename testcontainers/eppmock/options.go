package eppmock

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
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
	containerXSDDir       = "/etc/epp-mock/xsd"
	containerTLSCertPath  = "/tls/cert.pem"
	containerTLSKeyPath   = "/tls/key.pem"
)

// ErrArgConflict is returned when WithArgs sets a flag that a typed option also sets.
var ErrArgConflict = errors.New("eppmock: conflicting options")

// ErrEPPOnly is returned by RunRRI when an EPP-only option is used.
var ErrEPPOnly = errors.New("eppmock: option applies to the EPP server only")

// ErrRRIOnly is returned by RunEPP when an RRI-only option is used.
var ErrRRIOnly = errors.New("eppmock: RRI-only option")

const (
	rriAdminTokenEnv = "RRI_MOCK_ADMIN_TOKEN"
	rriAdminEnv      = "RRI_MOCK_ADMIN_ADDR"
)

var rriOnlyNames = []string{"WithRRIStateful", "WithRRIPreset", "WithRRIFaultMismatch"}

// WithRRIStateful switches RunRRI to the stateful RRI simulator (RRI_MOCK_MODE=stateful). Documentation-based, not OT&E-verified; needs image >= 1.5.0. RunEPP rejects it with ErrRRIOnly.
func WithRRIStateful() Option {
	return func(o *options) { o.rriStateful = true; o.require("WithRRIStateful") }
}

// WithRRIPreset selects the stateful RRI preset (RRI_MOCK_PROFILE): "generic" or "denic-test". It requires WithRRIStateful. Documentation-based, not OT&E-verified; needs image >= 1.5.0.
func WithRRIPreset(name string) Option {
	return func(o *options) { o.rriPreset = name; o.rriPresetSet = true; o.require("WithRRIPreset") }
}

// WithRRIFaultMismatch sets the RRI mismatch fault selector (RRI_MOCK_FAULT_MISMATCH); it works with scripted or stateful mode. Documentation-based, not OT&E-verified; needs image >= 1.5.0.
func WithRRIFaultMismatch(selector string) Option {
	return func(o *options) { o.rriMismatch = selector; o.rriMismatchSet = true; o.require("WithRRIFaultMismatch") }
}

// rriOnlyUsed returns the first RRI-only option in use, or "".
func (o *options) rriOnlyUsed() string {
	for _, r := range o.requires {
		for _, n := range rriOnlyNames {
			if r == n {
				return r
			}
		}
	}
	return ""
}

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
	return func(o *options) {
		o.rgp = true
		o.rgpPeriods = p
		o.require("WithRGP")
		if p.Redemption == GraceNone || p.PendingDelete == GraceNone || p.PendingRestore == GraceNone {
			o.require("GraceNone")
		}
	}
}

// GracePeriods are the RFC 3915 grace period lengths for WithGrace. A zero field keeps the server default
// (add 5d, renew 5d, auto-renew 45d, transfer 5d).
type GracePeriods struct{ Add, Renew, AutoRenew, Transfer time.Duration }

// WithGrace enables the RFC 3915 grace statuses (--grace) with optional period lengths. It needs WithRGP; the
// server rejects --grace without --rgp at startup. Not related to WithDeleteGrace.
func WithGrace(p GracePeriods) Option {
	return func(o *options) {
		o.grace = true
		o.gracePeriods = p
		o.require("WithGrace")
		if p.Add == GraceNone || p.Renew == GraceNone || p.AutoRenew == GraceNone || p.Transfer == GraceNone {
			o.require("GraceNone")
		}
	}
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
	return func(o *options) {
		o.transferLock = d
		o.transferLockSet = true
		o.require("WithTransferLock")
		if d == GraceNone {
			o.require("GraceNone")
		}
	}
}

// WithContactTransfer enables contact transfer commands (--contact-transfer).
func WithContactTransfer() Option {
	return func(o *options) { o.contactTransfer = true; o.require("WithContactTransfer") }
}

// WithHostAttr accepts inline nameservers (domain:hostAttr) on domain create and update (--host-attr).
// Needs a server image of 1.5.0 or newer.
func WithHostAttr() Option {
	return func(o *options) { o.hostAttr = true; o.require("WithHostAttr") }
}

// WithPollFormat selects how server-initiated poll messages are rendered (--poll-format): "generic" (default)
// or "profile" (registry-specific payloads). Any other value fails at Start. Needs a server image of 1.5.0 or newer.
func WithPollFormat(mode string) Option {
	return func(o *options) { o.pollFormat = mode; o.require("WithPollFormat") }
}

// WithValidateResponses checks every generated response against the embedded EPP schemas (--validate-responses).
// Failures are logged and counted on /metrics; wire bytes never change. Needs a server image of 1.5.0 or newer.
func WithValidateResponses() Option {
	return func(o *options) { o.validateResponses = true; o.require("WithValidateResponses") }
}

// WithValidateReplayedResponses extends the response check to replayed and fixture responses
// (--validate-responses-include-replay). It needs WithValidateResponses; without it Start fails. Needs a server
// image of 1.5.0 or newer.
func WithValidateReplayedResponses() Option {
	return func(o *options) { o.validateReplayed = true; o.require("WithValidateReplayedResponses") }
}

// WithValidateRequests checks every request against the embedded EPP schemas (--validate-requests): "off"
// (default), "warn" (log and count) or "reject" (answer 2001). Any other value fails at Start. Needs a server
// image of 1.5.0 or newer.
func WithValidateRequests(mode string) Option {
	return func(o *options) { o.validateRequests = mode; o.require("WithValidateRequests") }
}

// WithXSDDir loads every top-level *.xsd file of the host directory as extra schemas (--xsd-dir); the files are
// copied into the container. A schema whose targetNamespace matches a bundled one replaces it. Only useful with
// WithValidateResponses or WithValidateRequests. Needs a server image of 1.5.0 or newer.
func WithXSDDir(hostDir string) Option {
	return func(o *options) { o.xsdDirPath = hostDir; o.require("WithXSDDir") }
}

// WithRestoreMode selects the rgp:restore flow (--restore-mode): "report" (default, request then report) or
// "request" (op=request restores at once). Any other value fails at Start. Needs a server image of 1.5.0 or newer.
func WithRestoreMode(mode string) Option {
	return func(o *options) { o.restoreMode = mode; o.require("WithRestoreMode") }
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

	// Registry event classes (first ship in 1.5.0).
	PollRegistryLock   PollEvent = "registry_lock"
	PollRegistryUnlock PollEvent = "registry_unlock"
	PollSuspend        PollEvent = "suspend"
	PollReinstate      PollEvent = "reinstate"
	PollContactCleanup PollEvent = "contact_cleanup"
)

// WithPollEvents enables server-initiated poll messages for the given classes (--poll-events).
func WithPollEvents(classes ...PollEvent) Option {
	return func(o *options) {
		o.pollEvents = append(o.pollEvents, classes...)
		o.require("WithPollEvents")
		for _, c := range classes {
			switch c {
			case PollRegistryLock, PollRegistryUnlock, PollSuspend, PollReinstate, PollContactCleanup:
				o.require("WithPollEventClasses")
			case PollPurge, PollExpiry, PollAutoRenew, PollRestore, PollStatus, PollAll:
				// 1.4.0 classes: covered by the WithPollEvents gate alone.
			}
		}
	}
}

// WithPollEventPanData attaches domain:panData to the registry_lock, registry_unlock, suspend and reinstate poll
// messages (--poll-event-pandata). Needs an image of 1.5.0 or newer.
func WithPollEventPanData() Option {
	return func(o *options) { o.pollEventPanData = true; o.require("WithPollEventPanData") }
}

// PendingAction is a command kind that becomes a pending action awaiting registry approval (--pending-actions).
type PendingAction string

// Pending action kinds.
const (
	PendingCreate   PendingAction = "create"
	PendingRenew    PendingAction = "renew"
	PendingTransfer PendingAction = "transfer"
	PendingUpdate   PendingAction = "update"
	PendingAll      PendingAction = "all"
)

// WithPendingActions makes the given command kinds pending actions that wait for registry approval
// (--pending-actions). Needs an image of 1.5.0 or newer.
func WithPendingActions(kinds ...PendingAction) Option {
	return func(o *options) {
		o.pendingActions = append(o.pendingActions, kinds...)
		o.require("WithPendingActions")
	}
}

func (o *options) pendingActionsValue() string {
	s := make([]string, len(o.pendingActions))
	for i, c := range o.pendingActions {
		s[i] = string(c)
	}
	return strings.Join(s, ",")
}

// WithContactCleanupInterval runs one contact cleanup each time the virtual clock crosses a multiple of d from the
// clock start (--contact-cleanup-interval); 0 or GraceNone turns it off. Needs an image of 1.5.0 or newer.
func WithContactCleanupInterval(d time.Duration) Option {
	return func(o *options) {
		o.cleanupInterval = d
		o.cleanupIntervalSet = true
		o.require("WithContactCleanupInterval")
	}
}

// WithQuarantine turns on the EURid-style quarantine after a delete or expiry (--quarantine): the domain is
// frozen for d, restorable by renew, then purged with a quarantine_purge poll message. 0 or GraceNone is off. It
// cannot be combined with WithRGP or WithDeleteGrace. Needs an image of 1.5.0 or newer.
func WithQuarantine(d time.Duration) Option {
	return func(o *options) {
		o.quarantine = d
		o.quarantineSet = true
		o.require("WithQuarantine")
		if d == GraceNone {
			o.require("GraceNone")
		}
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
	return func(o *options) {
		o.deleteGrace = d
		o.deleteGraceSet = true
		o.require("WithDeleteGrace")
		if d == GraceNone {
			o.require("GraceNone")
		}
	}
}

// GraceNone disables one lifecycle duration (the server literal "none"): pass it as a GracePeriods field, to
// WithTransferLock, WithDeleteGrace or an RGPPeriods field. It needs an image >= 1.5.0. Any other negative duration is rejected.
// A zero GracePeriods field still means "not set" (the profile or ICANN default applies); to ask for the ICANN
// default length explicitly while a profile default is active, pass the literal default (for example 5*24*time.Hour).
const GraceNone time.Duration = math.MinInt64

// WithLifecycleDefaults applies the built-in profile's lifecycle default set (--lifecycle-defaults): grace windows,
// transfer settings, expiry mode, authInfo validity and, for internetx, RGP. It needs WithProfile(nicat|internetx|eurid)
// or WithProfileFile with a built-in base, stateful mode and an image >= 1.5.0. Options that set the same setting win.
func WithLifecycleDefaults() Option {
	return func(o *options) { o.lifecycleDefaults = true; o.require("WithLifecycleDefaults") }
}

// fmtLifecycleDur renders a lifecycle duration for the server: "none" for GraceNone, else the Go duration string.
func fmtLifecycleDur(d time.Duration) string {
	if d == GraceNone {
		return "none"
	}
	return d.String()
}

// WithAdmin enables the admin HTTP listener on AdminPort.
func WithAdmin() Option {
	return func(o *options) { o.admin = true; o.require("WithAdmin") }
}

// WithAdminToken sets a fixed admin token instead of a random one. It requires WithAdmin.
func WithAdminToken(token string) Option {
	return func(o *options) { o.adminToken = token; o.adminTokenSet = true; o.require("WithAdminToken") }
}

// WithFaultProfileYAML sets an inline fault profile (EPP_MOCK_FAULT_PROFILE_YAML), for example
// "response_delay: 1s". The server validates it at startup. EPP only; needs an image >= 1.5.0.
func WithFaultProfileYAML(yaml string) Option {
	return func(o *options) { o.faultYAML = yaml; o.faultYAMLSet = true; o.require("WithFaultProfileYAML") }
}

// WithSeedYAML sets inline seed YAML (EPP_MOCK_SEED_YAML) instead of a seed file. Mutually
// exclusive with WithSeed and WithSeedBytes. EPP only; needs an image >= 1.5.0.
func WithSeedYAML(yaml string) Option {
	return func(o *options) { o.seedYAML = yaml; o.seedYAMLSet = true; o.require("WithSeedYAML") }
}

// WithSplitWrites makes the server write each response in chunks of the given size, pausing
// delay between chunks (EPP_MOCK_SPLIT_WRITES, or RRI_MOCK_SPLIT_WRITES for RunRRI). bytes must be
// positive and delay must not be negative. Needs an image >= 1.5.0.
func WithSplitWrites(bytes int, delay time.Duration) Option {
	return func(o *options) {
		o.splitBytes, o.splitDelay, o.splitSet = bytes, delay, true
		o.require("WithSplitWrites")
	}
}

// WithMalformedFrame corrupts server responses with the given kind: length_overflow, length_huge,
// zero_length, short_header or truncate_close; RunEPP also accepts invalid_xml and garbage. On
// RunRRI it sets RRI_MOCK_MALFORMED_FRAME. On RunEPP it becomes the inline fault profile
// "malformed_frame: <kind>", so it conflicts with WithFaultProfileYAML (put malformed_frame in the
// YAML instead). Needs an image >= 1.5.0.
func WithMalformedFrame(kind string) Option {
	return func(o *options) { o.malformedFrame = kind; o.require("WithMalformedFrame") }
}

// WithTLSFiles serves the EPP TLS endpoint with a fixed certificate and key from the host paths
// instead of a generated pair. The files are copied to /tls/cert.pem and /tls/key.pem in the
// container. Conflicts with WithSAN, which only applies to generated certificates. EPP only;
// needs an image >= 1.5.0.
func WithTLSFiles(certPath, keyPath string) Option {
	return func(o *options) { o.tlsCertPath, o.tlsKeyPath = certPath, keyPath; o.require("WithTLSFiles") }
}

// splitValue renders the split-writes setting as "<bytes>[,<delay>]".
func (o *options) splitValue() string {
	if o.splitDelay == 0 {
		return strconv.Itoa(o.splitBytes)
	}
	return strconv.Itoa(o.splitBytes) + "," + o.splitDelay.String()
}

// effectiveFaultYAML is the inline fault profile handed to the EPP server: the explicit YAML, or the one built from WithMalformedFrame.
func (o *options) effectiveFaultYAML() (string, string) {
	if o.faultYAMLSet {
		return o.faultYAML, "WithFaultProfileYAML"
	}
	if o.malformedFrame != "" {
		return "malformed_frame: " + o.malformedFrame, "WithMalformedFrame"
	}
	return "", ""
}

var (
	rriMalformedKinds = []string{"length_overflow", "length_huge", "zero_length", "short_header", "truncate_close"}
	eppMalformedKinds = append(append([]string{}, rriMalformedKinds...), "invalid_xml", "garbage")
)

func validateSplit(o *options) error {
	if !o.splitSet {
		return nil
	}
	if o.splitBytes <= 0 {
		return errors.New("eppmock: WithSplitWrites: bytes must be positive")
	}
	if o.splitDelay < 0 {
		return errors.New("eppmock: WithSplitWrites: delay must not be negative")
	}
	return nil
}

func checkKind(kind string, allowed []string) error {
	for _, k := range allowed {
		if k == kind {
			return nil
		}
	}
	return fmt.Errorf("eppmock: WithMalformedFrame: unknown kind %q, want one of %s", kind, strings.Join(allowed, ", "))
}

// validateRRI checks the options RunRRI honours.
func (o *options) validateRRI() error {
	if o.rriPresetSet {
		if !o.rriStateful {
			return errors.New("eppmock: WithRRIPreset requires WithRRIStateful")
		}
		if o.rriPreset != "generic" && o.rriPreset != "denic-test" {
			return fmt.Errorf("eppmock: WithRRIPreset: unknown preset %q, want generic or denic-test", o.rriPreset)
		}
	}
	if o.rriMismatchSet && o.rriMismatch == "" {
		return errors.New("eppmock: WithRRIFaultMismatch: selector is empty")
	}
	if o.admin && !o.rriStateful {
		return errors.New("eppmock: WithAdmin for RunRRI requires WithRRIStateful")
	}
	if o.adminTokenSet && !o.admin {
		return errors.New("eppmock: WithAdminToken requires WithAdmin")
	}
	if o.adminTokenSet && o.adminToken == "" {
		return errors.New("eppmock: WithAdminToken: token is empty")
	}
	for _, c := range []struct {
		env, val string
		on       bool
		opt      string
	}{
		{"RRI_MOCK_MODE", "stateful", o.rriStateful, "WithRRIStateful"},
		{"RRI_MOCK_PROFILE", o.rriPreset, o.rriPresetSet, "WithRRIPreset"},
		{"RRI_MOCK_FAULT_MISMATCH", o.rriMismatch, o.rriMismatchSet, "WithRRIFaultMismatch"},
	} {
		if v, ok := o.env[c.env]; ok && c.on && v != c.val {
			return fmt.Errorf("%w: %s (WithEnv) vs %s", ErrArgConflict, c.env, c.opt)
		}
	}
	if o.malformedFrame != "" {
		if err := checkKind(o.malformedFrame, rriMalformedKinds); err != nil {
			return err
		}
	}
	return validateSplit(o)
}

// rriEnv is the RRI container environment: WithEnv entries plus the typed fault options.
func (o *options) rriEnv() map[string]string {
	m := make(map[string]string, len(o.env)+2)
	for k, v := range o.env {
		m[k] = v
	}
	if o.splitSet {
		m["RRI_MOCK_SPLIT_WRITES"] = o.splitValue()
	}
	if o.malformedFrame != "" {
		m["RRI_MOCK_MALFORMED_FRAME"] = o.malformedFrame
	}
	if o.rriStateful {
		m["RRI_MOCK_MODE"] = "stateful"
	}
	if o.rriPresetSet {
		m["RRI_MOCK_PROFILE"] = o.rriPreset
	}
	if o.rriMismatchSet {
		m["RRI_MOCK_FAULT_MISMATCH"] = o.rriMismatch
	}
	if o.admin {
		m[rriAdminEnv] = adminListen
		m[rriAdminTokenEnv] = o.adminToken
	}
	return m
}

// validateFaultOptions checks the Phase 27 options for RunEPP.
func (o *options) validateFaultOptions() error {
	if o.faultYAMLSet && o.faultYAML == "" {
		return errors.New("eppmock: WithFaultProfileYAML: YAML is empty")
	}
	if o.seedYAMLSet {
		if o.seedYAML == "" {
			return errors.New("eppmock: WithSeedYAML: YAML is empty")
		}
		if o.seedPath != "" {
			return fmt.Errorf("%w: WithSeed vs WithSeedYAML", ErrArgConflict)
		}
		if o.seedBytes != nil {
			return fmt.Errorf("%w: WithSeedBytes vs WithSeedYAML", ErrArgConflict)
		}
	}
	if o.malformedFrame != "" {
		if err := checkKind(o.malformedFrame, eppMalformedKinds); err != nil {
			return err
		}
		if o.faultYAMLSet {
			return fmt.Errorf("%w: WithMalformedFrame vs WithFaultProfileYAML: put malformed_frame in the YAML instead", ErrArgConflict)
		}
	}
	if err := validateSplit(o); err != nil {
		return err
	}
	if o.tlsCertPath != "" || o.tlsKeyPath != "" {
		if o.tlsCertPath == "" || o.tlsKeyPath == "" {
			return errors.New("eppmock: WithTLSFiles: both certPath and keyPath are required")
		}
		if len(o.san) > 0 {
			return fmt.Errorf("%w: WithSAN vs WithTLSFiles: SANs only apply to a generated certificate", ErrArgConflict)
		}
		if err := checkFile("WithTLSFiles", o.tlsCertPath); err != nil {
			return err
		}
		if err := checkFile("WithTLSFiles", o.tlsKeyPath); err != nil {
			return err
		}
	}
	return nil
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
	if name := o.rriOnlyUsed(); name != "" {
		return fmt.Errorf("%w: %s", ErrRRIOnly, name)
	}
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
		{"WithContactCleanupInterval", o.cleanupInterval}, {"WithQuarantine", o.quarantine},
	} {
		if d.v < 0 && d.v != GraceNone {
			return fmt.Errorf("eppmock: %s: duration must not be negative", d.opt)
		}
	}
	switch o.exdateMode {
	case "", ExdateOff, ExdateAutoRenew, ExdateExpire:
	default:
		return fmt.Errorf("eppmock: WithExdateMode: unknown mode %q", string(o.exdateMode))
	}
	switch o.restoreMode {
	case "", "report", "request":
	default:
		return fmt.Errorf("eppmock: WithRestoreMode: unknown mode %q (want report or request)", o.restoreMode)
	}
	switch o.pollFormat {
	case "", "generic", "profile":
	default:
		return fmt.Errorf("eppmock: WithPollFormat: unknown mode %q (want generic or profile)", o.pollFormat)
	}
	switch o.validateRequests {
	case "", "off", "warn", "reject":
	default:
		return fmt.Errorf("eppmock: WithValidateRequests: unknown mode %q (want off, warn or reject)", o.validateRequests)
	}
	if o.xsdDirPath != "" {
		fi, err := os.Stat(o.xsdDirPath)
		if err != nil {
			return fmt.Errorf("eppmock: WithXSDDir: %w", err)
		}
		if !fi.IsDir() {
			return fmt.Errorf("eppmock: WithXSDDir: %s is not a directory", o.xsdDirPath)
		}
	}
	if o.validateReplayed && !o.validateResponses {
		return errors.New("eppmock: WithValidateReplayedResponses needs WithValidateResponses")
	}
	for _, c := range o.pollEvents {
		switch c {
		case PollPurge, PollExpiry, PollAutoRenew, PollRestore, PollStatus, PollAll,
			PollRegistryLock, PollRegistryUnlock, PollSuspend, PollReinstate, PollContactCleanup:
		default:
			return fmt.Errorf("eppmock: WithPollEvents: unknown event class %q", string(c))
		}
	}
	for _, c := range o.pendingActions {
		switch c {
		case PendingCreate, PendingRenew, PendingTransfer, PendingUpdate, PendingAll:
		default:
			return fmt.Errorf("eppmock: WithPendingActions: unknown pending action %q", string(c))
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
	if o.lifecycleDefaults {
		hasFile := o.profileFilePath != "" || o.profileFileBytes != nil
		if !hasFile && (o.profile == "" || o.profile == ProfileGeneric) {
			return errors.New("eppmock: WithLifecycleDefaults requires WithProfile(nicat|internetx|eurid) or WithProfileFile")
		}
		if o.mode == ModeStateless {
			return errors.New("eppmock: WithLifecycleDefaults requires WithMode(ModeStateful)")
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
	if err := o.validateFaultOptions(); err != nil {
		return err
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
				a = append(a, d.flag, fmtLifecycleDur(d.v))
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
				a = append(a, d.flag, fmtLifecycleDur(d.v))
			}
		}
	}
	if o.lifecycleDefaults {
		a = append(a, "-lifecycle-defaults")
	}
	if o.exdateMode != "" {
		a = append(a, "-exdate-mode", string(o.exdateMode))
	}
	if o.transferLockSet {
		a = append(a, "-transfer-lock", fmtLifecycleDur(o.transferLock))
	}
	if o.contactTransfer {
		a = append(a, "-contact-transfer")
	}
	if o.hostAttr {
		a = append(a, "-host-attr")
	}
	if o.restoreMode != "" {
		a = append(a, "-restore-mode", o.restoreMode)
	}
	if o.pollFormat != "" {
		a = append(a, "-poll-format", o.pollFormat)
	}
	if o.validateRequests != "" {
		a = append(a, "-validate-requests", o.validateRequests)
	}
	if o.xsdDirPath != "" {
		a = append(a, "-xsd-dir", containerXSDDir)
	}
	if o.validateResponses {
		a = append(a, "-validate-responses")
	}
	if o.validateReplayed {
		a = append(a, "-validate-responses-include-replay")
	}
	if len(o.pollEvents) > 0 {
		a = append(a, "-poll-events", o.pollEventsValue())
	}
	if len(o.pendingActions) > 0 {
		a = append(a, "-pending-actions", o.pendingActionsValue())
	}
	if o.cleanupIntervalSet {
		a = append(a, "-contact-cleanup-interval", fmtLifecycleDur(o.cleanupInterval))
	}
	if o.quarantineSet {
		a = append(a, "-quarantine", fmtLifecycleDur(o.quarantine))
	}
	if o.pollEventPanData {
		a = append(a, "-poll-event-pandata")
	}
	if o.transferWindowSet {
		a = append(a, "-transfer-window", o.transferWindow.String())
	}
	if o.deleteGraceSet {
		a = append(a, "-delete-grace", fmtLifecycleDur(o.deleteGrace))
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
	set(o.rgpPeriods.Redemption != 0, "rgp-redemption", "WithRGP", fmtLifecycleDur(o.rgpPeriods.Redemption))
	set(o.rgpPeriods.PendingDelete != 0, "rgp-pending-delete", "WithRGP", fmtLifecycleDur(o.rgpPeriods.PendingDelete))
	set(o.rgpPeriods.PendingRestore != 0, "rgp-pending-restore", "WithRGP", fmtLifecycleDur(o.rgpPeriods.PendingRestore))
	set(o.grace, "grace", "WithGrace", "true")
	set(o.gracePeriods.Add != 0, "add-grace", "WithGrace", fmtLifecycleDur(o.gracePeriods.Add))
	set(o.gracePeriods.Renew != 0, "renew-grace", "WithGrace", fmtLifecycleDur(o.gracePeriods.Renew))
	set(o.gracePeriods.AutoRenew != 0, "autorenew-grace", "WithGrace", fmtLifecycleDur(o.gracePeriods.AutoRenew))
	set(o.gracePeriods.Transfer != 0, "transfer-grace", "WithGrace", fmtLifecycleDur(o.gracePeriods.Transfer))
	set(o.lifecycleDefaults, "lifecycle-defaults", "WithLifecycleDefaults", "true")
	set(o.exdateMode != "", "exdate-mode", "WithExdateMode", string(o.exdateMode))
	set(o.transferLockSet, "transfer-lock", "WithTransferLock", fmtLifecycleDur(o.transferLock))
	set(o.contactTransfer, "contact-transfer", "WithContactTransfer", "true")
	set(o.hostAttr, "host-attr", "WithHostAttr", "true")
	set(o.restoreMode != "", "restore-mode", "WithRestoreMode", o.restoreMode)
	set(o.pollFormat != "", "poll-format", "WithPollFormat", o.pollFormat)
	set(o.validateRequests != "", "validate-requests", "WithValidateRequests", o.validateRequests)
	set(o.xsdDirPath != "", "xsd-dir", "WithXSDDir", containerXSDDir)
	set(o.validateResponses, "validate-responses", "WithValidateResponses", "true")
	set(o.validateReplayed, "validate-responses-include-replay", "WithValidateReplayedResponses", "true")
	set(len(o.pollEvents) > 0, "poll-events", "WithPollEvents", o.pollEventsValue())
	set(len(o.pendingActions) > 0, "pending-actions", "WithPendingActions", o.pendingActionsValue())
	set(o.cleanupIntervalSet, "contact-cleanup-interval", "WithContactCleanupInterval", fmtLifecycleDur(o.cleanupInterval))
	set(o.quarantineSet, "quarantine", "WithQuarantine", fmtLifecycleDur(o.quarantine))
	set(o.pollEventPanData, "poll-event-pandata", "WithPollEventPanData", "true")
	set(o.transferWindowSet, "transfer-window", "WithTransferWindow", o.transferWindow.String())
	set(o.deleteGraceSet, "delete-grace", "WithDeleteGrace", fmtLifecycleDur(o.deleteGrace))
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
	if y, opt := o.effectiveFaultYAML(); opt != "" {
		set(true, "fault-profile-yaml", opt, y)
	}
	set(o.seedYAMLSet, "seed-yaml", "WithSeedYAML", o.seedYAML)
	set(o.splitSet, "split-writes", "WithSplitWrites", o.splitValue())
	set(o.tlsCertPath != "", "tls-cert", "WithTLSFiles", containerTLSCertPath)
	set(o.tlsKeyPath != "", "tls-key", "WithTLSFiles", containerTLSKeyPath)
	return m
}

func (o *options) containerFiles() []testcontainers.ContainerFile {
	var files []testcontainers.ContainerFile
	for _, f := range []struct{ host, ctr string }{
		{o.profileFilePath, containerProfilePath},
		{o.seedPath, containerSeedPath},
		{o.fixturesPath, containerFixturesPath},
		{o.replayPath, containerReplayPath},
		{o.tlsCertPath, containerTLSCertPath},
		{o.tlsKeyPath, containerTLSKeyPath},
	} {
		if f.host != "" {
			files = append(files, testcontainers.ContainerFile{HostFilePath: f.host, ContainerFilePath: f.ctr, FileMode: 0o644})
		}
	}
	if o.xsdDirPath != "" {
		if entries, err := os.ReadDir(o.xsdDirPath); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".xsd") {
					continue
				}
				files = append(files, testcontainers.ContainerFile{HostFilePath: filepath.Join(o.xsdDirPath, e.Name()), ContainerFilePath: containerXSDDir + "/" + e.Name(), FileMode: 0o644})
			}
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
	for _, r := range o.requires {
		switch r {
		case "WithSplitWrites", "WithMalformedFrame", "WithRRIStateful", "WithRRIPreset", "WithRRIFaultMismatch", "WithAdmin", "WithAdminToken":
		default:
			return r
		}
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
	if y, opt := o.effectiveFaultYAML(); opt != "" {
		m["EPP_MOCK_FAULT_PROFILE_YAML"] = y
	}
	if o.seedYAMLSet {
		m["EPP_MOCK_SEED_YAML"] = o.seedYAML
	}
	if o.splitSet {
		m["EPP_MOCK_SPLIT_WRITES"] = o.splitValue()
	}
	if o.tlsCertPath != "" {
		m["EPP_MOCK_TLS_CERT"] = containerTLSCertPath
		m["EPP_MOCK_TLS_KEY"] = containerTLSKeyPath
	}
	return m
}

// resolveAdminToken picks the admin token: a WithAdminToken value, else a token the caller
// put in WithEnv (adopted, never replaced), else a fresh random one.
func (o *options) resolveAdminToken() error {
	return o.resolveAdminTokenFrom(adminTokenEnv)
}

func (o *options) resolveAdminTokenFrom(envName string) error {
	if !o.admin || o.adminTokenSet {
		return nil
	}
	if t := o.env[envName]; t != "" {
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
