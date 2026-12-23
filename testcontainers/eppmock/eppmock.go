package eppmock

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// EPPPort is the container port of the EPP (TLS) mock server.
	EPPPort = "7700/tcp"
	// RRIPort is the container port of the DENIC RRI (plain TCP) mock server.
	RRIPort = "7701/tcp"

	defaultStartupTimeout = 30 * time.Second
	rriEntrypoint         = "/mock-rri-server"
)

// ErrSANNotSupported is returned by RunRRI when WithSAN is used, because the
// RRI server speaks plain TCP and has no certificate.
var ErrSANNotSupported = errors.New("eppmock: WithSAN applies to the EPP server only")

type options struct {
	image          string
	args           []string
	san            []string
	startupTimeout time.Duration

	mode             Mode
	profile          string
	seedPath         string
	profileFilePath  string
	profileFileBytes []byte
	fixturesPath     string
	replayPath       string
	seedBytes        []byte
	fixturesBytes    []byte
	replayBytes      []byte
	replayStrict     bool
	clockStart       time.Time
	clockStartSet    bool
	stateScope       StateScope
	rgp              bool
	rgpPeriods       RGPPeriods
	clock            ClockMode

	grace              bool
	gracePeriods       GracePeriods
	exdateMode         ExdateMode
	transferLock       time.Duration
	transferLockSet    bool
	lifecycleDefaults  bool
	contactTransfer    bool
	hostAttr           bool
	restoreMode        string
	pollFormat         string
	validateResponses  bool
	validateReplayed   bool
	validateRequests   string
	xsdDirPath         string
	pollEvents         []PollEvent
	pollEventPanData   bool
	pendingActions     []PendingAction
	cleanupInterval    time.Duration
	cleanupIntervalSet bool
	quarantine         time.Duration
	quarantineSet      bool

	transferWindow, deleteGrace       time.Duration
	transferWindowSet, deleteGraceSet bool

	record bool
	redact RedactLevel

	faultYAML      string
	faultYAMLSet   bool
	seedYAML       string
	seedYAMLSet    bool
	splitBytes     int
	splitDelay     time.Duration
	splitSet       bool
	malformedFrame string
	tlsCertPath    string
	tlsKeyPath     string

	rriStateful    bool
	rriPreset      string
	rriPresetSet   bool
	rriMismatch    string
	rriMismatchSet bool

	admin         bool
	adminToken    string
	adminTokenSet bool
	env           map[string]string
	requires      []string
}

// Option customises RunEPP and RunRRI.
type Option func(*options)

// WithImage sets the full image reference, for example "riftcell/epp-mock:latest".
func WithImage(ref string) Option {
	return func(o *options) { o.image = ref }
}

// WithArgs appends server flags such as fault-injection options.
func WithArgs(args ...string) Option {
	return func(o *options) { o.args = append(o.args, args...) }
}

// WithSAN adds subject alternative names to the EPP server certificate.
// It is only valid for RunEPP.
func WithSAN(names ...string) Option {
	return func(o *options) { o.san = append(o.san, names...) }
}

// WithStartupTimeout sets how long to wait for the server to report that it is listening.
func WithStartupTimeout(d time.Duration) Option {
	return func(o *options) { o.startupTimeout = d }
}

// EPPContainer is a running EPP mock server container.
type EPPContainer struct {
	*testcontainers.DockerContainer
	admin      bool
	adminToken string

	// image and imageLabel record the image reference and its version label at start, for call-time gates (Metrics); labelKnown is false when the label could not be read.
	image      string
	imageLabel string
	labelKnown bool

	record   bool
	recMu    sync.Mutex
	recCache []byte
	stopped  atomic.Bool

	// adminAddrOverride bypasses PortEndpoint (unit tests only).
	adminAddrOverride string
}

// RRIContainer is a running RRI mock server container.
type RRIContainer struct {
	*testcontainers.DockerContainer
	admin      bool
	adminToken string

	// image and imageLabel record the image reference and its version label at start, for call-time gates.
	image      string
	imageLabel string
	labelKnown bool

	// adminAddrOverride bypasses PortEndpoint (unit tests only).
	adminAddrOverride string
}

func newOptions(opts []Option) *options {
	o := &options{image: DefaultImage, startupTimeout: defaultStartupTimeout}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// RunEPP starts the EPP mock server (TLS, self-signed certificate, any credentials accepted).
// Option and conflict errors are returned before Docker is touched.
func RunEPP(ctx context.Context, opts ...Option) (*EPPContainer, error) {
	o := newOptions(opts)
	if err := o.validateEPP(); err != nil {
		return nil, err
	}
	if err := o.checkConflicts(); err != nil {
		return nil, err
	}
	if err := o.resolveAdminToken(); err != nil {
		return nil, err
	}

	ports := []string{EPPPort}
	extra := []testcontainers.ContainerCustomizer{testcontainers.WithCmd(o.eppArgs()...)}
	if files := o.containerFiles(); len(files) > 0 {
		extra = append(extra, testcontainers.WithFiles(files...))
	}
	if o.admin {
		ports = append(ports, AdminPort)
	}
	if env := o.mergedEnv(); len(env) > 0 {
		extra = append(extra, testcontainers.WithEnv(env))
	}

	ctr, err := run(ctx, o, ports, "mock-epp-server listening on", extra...)
	if err != nil {
		return nil, fmt.Errorf("eppmock: run epp container: %w", err)
	}
	c := &EPPContainer{DockerContainer: ctr, admin: o.admin, adminToken: o.adminToken, record: o.record, image: o.image}
	if info, ierr := ctr.Inspect(ctx); ierr == nil && info.Config != nil {
		c.imageLabel, c.labelKnown = info.Config.Labels[VersionLabel], true
	}
	return c, nil
}

// RunRRI starts the DENIC RRI mock server (plain TCP, any credentials accepted).
func RunRRI(ctx context.Context, opts ...Option) (*RRIContainer, error) {
	o := newOptions(opts)
	if len(o.san) > 0 {
		return nil, ErrSANNotSupported
	}
	if name := o.rriUnsupported(); name != "" {
		return nil, fmt.Errorf("%w: %s", ErrEPPOnly, name)
	}
	if err := o.validateRRI(); err != nil {
		return nil, err
	}
	if err := o.resolveAdminTokenFrom(rriAdminTokenEnv); err != nil {
		return nil, err
	}
	rriPorts := []string{RRIPort}
	if o.admin {
		rriPorts = append(rriPorts, AdminPort)
	}

	rriExtra := []testcontainers.ContainerCustomizer{
		testcontainers.WithEntrypoint(rriEntrypoint),
		testcontainers.WithCmd(o.args...),
	}
	if env := o.rriEnv(); len(env) > 0 {
		rriExtra = append(rriExtra, testcontainers.WithEnv(env))
	}
	ctr, err := run(ctx, o, rriPorts, "mock-rri-server listening on", rriExtra...)
	if err != nil {
		return nil, fmt.Errorf("eppmock: run rri container: %w", err)
	}
	c := &RRIContainer{DockerContainer: ctr, admin: o.admin, adminToken: o.adminToken, image: o.image}
	if info, ierr := ctr.Inspect(ctx); ierr == nil && info.Config != nil {
		c.imageLabel, c.labelKnown = info.Config.Labels[VersionLabel], true
	}
	return c, nil
}

func run(ctx context.Context, o *options, ports []string, logLine string, extra ...testcontainers.ContainerCustomizer) (*testcontainers.DockerContainer, error) {
	strategies := []wait.Strategy{wait.ForLog(logLine)}
	for _, p := range ports {
		strategies = append(strategies, wait.ForListeningPort(p))
		if p == AdminPort {
			strategies = append(strategies, wait.ForHTTP("/healthz").WithPort(AdminPort))
		}
	}
	customizers := []testcontainers.ContainerCustomizer{
		testcontainers.WithExposedPorts(ports...),
		testcontainers.WithWaitStrategy(wait.ForAll(strategies...).WithStartupTimeoutDefault(o.startupTimeout).WithDeadline(o.startupTimeout)),
	}
	if gate := versionGate(o); gate != nil {
		customizers = append(customizers, gate)
	}
	customizers = append(customizers, extra...)

	ctr, err := testcontainers.Run(ctx, o.image, customizers...)
	if err != nil {
		// Run may return a created-but-failed container; remove it so it does not leak.
		if ctr != nil {
			if termErr := ctr.Terminate(ctx); termErr != nil {
				return nil, errors.Join(fmt.Errorf("start container: %w", err), fmt.Errorf("terminate container: %w", termErr))
			}
		}
		return nil, fmt.Errorf("start container: %w", err)
	}
	return ctr, nil
}

// Addr returns the host:port the EPP server is reachable at from the test process.
func (c *EPPContainer) Addr(ctx context.Context) (string, error) {
	addr, err := c.PortEndpoint(ctx, EPPPort, "")
	if err != nil {
		return "", fmt.Errorf("eppmock: epp endpoint: %w", err)
	}
	return addr, nil
}

// Addr returns the host:port the RRI server is reachable at from the test process.
func (c *RRIContainer) Addr(ctx context.Context) (string, error) {
	addr, err := c.PortEndpoint(ctx, RRIPort, "")
	if err != nil {
		return "", fmt.Errorf("eppmock: rri endpoint: %w", err)
	}
	return addr, nil
}
