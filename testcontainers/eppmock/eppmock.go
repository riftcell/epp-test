package eppmock

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// DefaultImage is the image reference used when WithImage is not given.
	DefaultImage = "riftcell/epp-mock:v1.2.1"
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
func RunEPP(ctx context.Context, opts ...Option) (*EPPContainer, error) {
	o := newOptions(opts)

	var cmd []string
	if len(o.san) > 0 {
		cmd = append(cmd, "-san", strings.Join(o.san, ","))
	}
	cmd = append(cmd, o.args...)

	ctr, err := run(ctx, o, EPPPort, "mock-epp-server listening on", testcontainers.WithCmd(cmd...))
	if err != nil {
		return nil, fmt.Errorf("eppmock: run epp container: %w", err)
	}
	return &EPPContainer{DockerContainer: ctr}, nil
}

// RunRRI starts the DENIC RRI mock server (plain TCP, any credentials accepted).
func RunRRI(ctx context.Context, opts ...Option) (*RRIContainer, error) {
	o := newOptions(opts)
	if len(o.san) > 0 {
		return nil, ErrSANNotSupported
	}

	ctr, err := run(ctx, o, RRIPort, "mock-rri-server listening on",
		testcontainers.WithEntrypoint(rriEntrypoint),
		testcontainers.WithCmd(o.args...),
	)
	if err != nil {
		return nil, fmt.Errorf("eppmock: run rri container: %w", err)
	}
	return &RRIContainer{DockerContainer: ctr}, nil
}

func run(ctx context.Context, o *options, port, logLine string, extra ...testcontainers.ContainerCustomizer) (*testcontainers.DockerContainer, error) {
	customizers := []testcontainers.ContainerCustomizer{
		testcontainers.WithExposedPorts(port),
		testcontainers.WithWaitStrategy(wait.ForLog(logLine).WithStartupTimeout(o.startupTimeout)),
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
