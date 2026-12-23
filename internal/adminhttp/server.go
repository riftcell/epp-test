package adminhttp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// ValidateBind enforces: loopback (localhost, 127.0.0.0/8, ::1) works with or without a token; any other host,
// including "" and unspecified addresses, needs a token. No DNS lookups. tokenEnvHint names the env var in the error.
func ValidateBind(addr, token, tokenEnvHint string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid admin address %q: %w", addr, err)
	}
	if token != "" || isLoopback(host) {
		return nil
	}
	return fmt.Errorf("admin address %q is not a loopback address: set --admin-token or %s", addr, tokenEnvHint)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// Listen validates the bind and binds addr, failing fast.
func Listen(addr, token, tokenEnvHint string) (net.Listener, error) {
	if err := ValidateBind(addr, token, tokenEnvHint); err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("admin listen %q: %w", addr, err)
	}
	return ln, nil
}

// Server is a running admin listener.
type Server struct {
	ln   net.Listener
	srv  *http.Server
	done chan struct{}
}

// Serve serves handler on ln in a goroutine; the returned Server owns ln.
func Serve(ln net.Listener, handler http.Handler, logf func(string, ...any)) *Server {
	if logf == nil {
		logf = log.Printf
	}
	s := &Server{
		ln:   ln,
		srv:  &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second},
		done: make(chan struct{}),
	}
	go func() {
		defer close(s.done)
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logf("admin: serve: %v", err)
		}
	}()
	return s
}

// Addr returns the bound listen address.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Shutdown stops the listener and waits for the serve goroutine; ErrServerClosed is treated as success.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.srv.Shutdown(ctx)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("admin shutdown: %w", err)
	}
	select {
	case <-s.done:
	case <-ctx.Done():
		return fmt.Errorf("admin shutdown: %w", ctx.Err())
	}
	return nil
}
