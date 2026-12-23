// Package healthprobe defines the marker shared by the mock servers and their health probes, and
// the auto-detecting "healthcheck" subcommand implementation both binaries share.
package healthprobe

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProbeServerName is the TLS SNI value a health probe presents. Servers complete the handshake for
// it, close the connection quietly and do not count it as a session or consume a fault sequence
// number.
const ProbeServerName = "epp-mock-healthcheck"

const (
	defaultEPPAddr = "127.0.0.1:7700"
	defaultRRIAddr = "127.0.0.1:7701"
	defaultTimeout = 3 * time.Second
)

// ProbeEPP completes a TLS handshake with addr using the probe SNI and closes the connection. It
// sends and reads no EPP data.
func ProbeEPP(ctx context.Context, addr string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: timeout},
		Config: &tls.Config{
			ServerName:         ProbeServerName,
			InsecureSkipVerify: true, //nolint:gosec // liveness probe: no data is sent or trusted
			MinVersion:         tls.VersionTLS12,
		},
	}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("epp probe %s: %w", addr, err)
	}
	if err := c.Close(); err != nil {
		return fmt.Errorf("close probe connection: %w", err)
	}
	return nil
}

// ProbeRRI opens and closes a plain TCP connection to addr. It sends no data.
func ProbeRRI(ctx context.Context, addr string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("rri probe %s: %w", addr, err)
	}
	if err := c.Close(); err != nil {
		return fmt.Errorf("close probe connection: %w", err)
	}
	return nil
}

// dialHost replaces a wildcard listen host with loopback so the address can be dialed.
func dialHost(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func addrFromEnv(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return dialHost(v)
	}
	return def
}

// AddrDir is where a running mock server records the address it listens on, one file per server
// kind (epp.addr, rri.addr). The image creates the directory; where it does not exist (a binary run
// on a host) nothing is written and the healthcheck uses the env vars. Tests replace it.
var AddrDir = "/run/epp-mock"

func addrFile(kind string) string { return filepath.Join(AddrDir, kind+".addr") }

// Announce records addr, the address the kind ("epp" or "rri") server is listening on, so the
// healthcheck finds the server however it was started (flags, env vars, --init, wrapper scripts).
// It does nothing when AddrDir does not exist. The returned func removes the file; call it on
// shutdown. An error means the directory exists but the file could not be written (for example a
// read-only root filesystem); the healthcheck then falls back to the env vars.
func Announce(kind, addr string) (remove func(), err error) {
	noop := func() {}
	st, err := os.Stat(AddrDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return noop, nil
	case err != nil:
		return noop, fmt.Errorf("record listen address: %w", err)
	case !st.IsDir():
		return noop, nil
	}
	f, err := os.CreateTemp(AddrDir, "."+kind+".addr-*")
	if err != nil {
		return noop, fmt.Errorf("record listen address: %w", err)
	}
	tmp := f.Name()
	_, werr := f.WriteString(addr + "\n")
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp) //nolint:errcheck // best-effort cleanup of a partial temp file
		return noop, fmt.Errorf("record listen address: %w", err)
	}
	if err := os.Rename(tmp, addrFile(kind)); err != nil {
		_ = os.Remove(tmp) //nolint:errcheck // best-effort cleanup of a partial temp file
		return noop, fmt.Errorf("record listen address: %w", err)
	}
	return func() { _ = os.Remove(addrFile(kind)) }, nil //nolint:errcheck // best-effort removal on shutdown
}

// announced returns the address the kind server recorded with Announce, if any.
func announced(kind string) (string, bool) {
	b, err := os.ReadFile(addrFile(kind))
	if err != nil {
		return "", false
	}
	a := strings.TrimSpace(string(b))
	return a, a != ""
}

// Run executes the healthcheck subcommand and returns the exit code: 0 healthy, 1 unhealthy, 2 usage.
// It never reads the mock servers' flag defaults, so unrelated invalid configuration cannot affect it.
// Address precedence: -addr, then the address the running server recorded with Announce, then
// $EPP_MOCK_ADDR / $RRI_MOCK_ADDR, then the built-in defaults.
func Run(args []string, _, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	target := fs.String("target", "auto", "server to probe: auto|epp|rri")
	addr := fs.String("addr", "", "explicit host:port (default: the address the running server recorded, else $EPP_MOCK_ADDR / $RRI_MOCK_ADDR)")
	timeout := fs.Duration("timeout", defaultTimeout, "per-probe timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || *timeout <= 0 {
		say(stderr, "usage: healthcheck [-target auto|epp|rri] [-addr host:port] [-timeout 3s]\n")
		return 2
	}
	eppAddr := addrFromEnv(getenv, "EPP_MOCK_ADDR", defaultEPPAddr)
	rriAddr := addrFromEnv(getenv, "RRI_MOCK_ADDR", defaultRRIAddr)
	if a, ok := announced("epp"); ok {
		eppAddr = dialHost(a)
	}
	if a, ok := announced("rri"); ok {
		rriAddr = dialHost(a)
	}
	if *addr != "" {
		eppAddr, rriAddr = dialHost(*addr), dialHost(*addr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout*2)
	defer cancel()

	var errs []error
	switch *target {
	case "epp":
		errs = append(errs, ProbeEPP(ctx, eppAddr, *timeout))
	case "rri":
		errs = append(errs, ProbeRRI(ctx, rriAddr, *timeout))
	case "auto":
		eerr := ProbeEPP(ctx, eppAddr, *timeout)
		if eerr == nil {
			return 0
		}
		errs = append(errs, eerr, ProbeRRI(ctx, rriAddr, *timeout))
	default:
		say(stderr, "healthcheck: unknown -target %q\n", *target)
		return 2
	}
	for _, e := range errs {
		if e == nil {
			return 0
		}
	}
	say(stderr, "healthcheck: unhealthy: %v\n", errors.Join(errs...))
	return 1
}

// say writes a diagnostic line; a failed write to stderr has nowhere to be reported.
func say(w io.Writer, format string, a ...any) {
	if _, err := fmt.Fprintf(w, format, a...); err != nil {
		return
	}
}
