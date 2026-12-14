package eppmock

import (
	"context"
	"errors"
	"fmt"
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

	mode          Mode
	profile       string
	seedPath      string
	fixturesPath  string
	replayPath    string
	replayStrict  bool
	clockStart    time.Time
	clockStartSet bool
	stateScope    StateScope
	admin         bool
	adminToken    string
	adminTokenSet bool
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
}

// RRIContainer is a running RRI mock server container.
type RRIContainer struct {
	*testcontainers.DockerContainer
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
	if o.admin && !o.adminTokenSet {
		tok, err := newToken()
		if err != nil {
			return nil, err
		}
		o.adminToken = tok
	}

	ports := []string{EPPPort}
	extra := []testcontainers.ContainerCustomizer{testcontainers.WithCmd(o.eppArgs()...)}
	if files := o.containerFiles(); len(files) > 0 {
		extra = append(extra, testcontainers.WithFiles(files...))
	}
	if o.admin {
		ports = append(ports, AdminPort)
		extra = append(extra, testcontainers.WithEnv(map[string]string{adminTokenEnv: o.adminToken}))
	}

	ctr, err := run(ctx, o, ports, "mock-epp-server listening on", extra...)
	if err != nil {
		return nil, fmt.Errorf("eppmock: run epp container: %w", err)
	}
	return &EPPContainer{DockerContainer: ctr, admin: o.admin, adminToken: o.adminToken}, nil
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

	ctr, err := run(ctx, o, []string{RRIPort}, "mock-rri-server listening on",
		testcontainers.WithEntrypoint(rriEntrypoint),
		testcontainers.WithCmd(o.args...),
	)
	if err != nil {
		return nil, fmt.Errorf("eppmock: run rri container: %w", err)
	}
	return &RRIContainer{DockerContainer: ctr}, nil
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
