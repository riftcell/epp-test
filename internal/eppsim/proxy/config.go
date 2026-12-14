package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// ParseUpstream splits a "host:port" upstream address. Schemes and paths are rejected.
func ParseUpstream(s string) (host, port string, err error) {
	if strings.Contains(s, "://") || strings.Contains(s, "/") {
		return "", "", fmt.Errorf("proxy: upstream %q: want host:port without scheme or path", s)
	}
	host, port, err = net.SplitHostPort(s)
	if err != nil {
		return "", "", fmt.Errorf("proxy: upstream %q: want host:port: %w", s, err)
	}
	if host == "" {
		return "", "", fmt.Errorf("proxy: upstream %q: empty host", s)
	}
	n, perr := strconv.ParseUint(port, 10, 16)
	if perr != nil || n == 0 {
		return "", "", fmt.Errorf("proxy: upstream %q: invalid port %q", s, port)
	}
	return host, port, nil
}

// BuildUpstreamTLS builds the verified TLS config for the upstream connection. caFile adds a root pool (system
// roots when empty); certFile and keyFile give an optional mTLS client certificate and must be set together.
func BuildUpstreamTLS(host, certFile, keyFile, caFile string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if caFile != "" {
		b, err := os.ReadFile(caFile) //nolint:gosec // operator-supplied CA path
		if err != nil {
			return nil, fmt.Errorf("--upstream-ca %s: %w", caFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("--upstream-ca %s: no PEM certificates", caFile)
		}
		cfg.RootCAs = pool
	}
	if (certFile == "") != (keyFile == "") {
		return nil, fmt.Errorf("--upstream-cert and --upstream-key must be set together")
	}
	if certFile != "" {
		c, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("--upstream-cert/--upstream-key: load %s: %w", certFile, err)
		}
		cfg.Certificates = []tls.Certificate{c}
	}
	return cfg, nil
}

// CheckBind refuses non-loopback listen addresses unless allowNonLoopback is set.
func CheckBind(addr string, allowNonLoopback bool) error {
	if allowNonLoopback {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err == nil {
		if host == "localhost" {
			return nil
		}
		if ip, perr := netip.ParseAddr(host); perr == nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("proxy: refusing to listen on %s: the recording proxy binds to loopback only; pass --allow-nonloopback-proxy to override", addr)
}
