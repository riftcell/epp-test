package admin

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

// ValidateBind enforces D-14: loopback (localhost, 127.0.0.0/8, ::1) works with or without a token; any other
// host, including "" and unspecified addresses, needs a token. No DNS lookups.
func ValidateBind(addr, token string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid admin address %q: %w", addr, err)
	}
	if token != "" || isLoopback(host) {
		return nil
	}
	return fmt.Errorf("admin address %q is not a loopback address: set --admin-token or EPP_MOCK_ADMIN_TOKEN", addr)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// Server is a running admin listener.
type Server struct {
	ln   net.Listener
	srv  *http.Server
	done chan struct{}
}

// Listen validates the bind (ValidateBind) and binds addr, failing fast. Callers that must claim the port before
// doing other work pair it with Serve.
func Listen(addr, token string) (net.Listener, error) {
	if err := ValidateBind(addr, token); err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("admin listen %q: %w", addr, err)
	}
	return ln, nil
}

// Serve serves New(c, o) on ln in a goroutine; the returned Server owns ln.
func Serve(ln net.Listener, c Controller, o Options) *Server {
	s := &Server{
		ln:   ln,
		srv:  &http.Server{Handler: New(c, o), ReadHeaderTimeout: 5 * time.Second},
		done: make(chan struct{}),
	}
	go func() {
		defer close(s.done)
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("admin: serve: %v", err)
		}
	}()
	return s
}

// Start is Listen followed by Serve.
func Start(addr string, c Controller, o Options) (*Server, error) {
	ln, err := Listen(addr, o.Token)
	if err != nil {
		return nil, err
	}
	return Serve(ln, c, o), nil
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
