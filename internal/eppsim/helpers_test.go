//go:build unit

package eppsim

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

// startServer serves s on 127.0.0.1:0 (plain TCP) and returns the address.
// t.Cleanup cancels the context and waits for Serve to return.
func startServer(t *testing.T, s *Server) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		require.NoError(t, <-done)
	})
	return ln.Addr().String()
}

// dialServer connects to addr, discards the greeting and closes on cleanup.
func dialServer(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = frame.ReadFrame(c)
	require.NoError(t, err)
	return c
}

// roundTrip writes req as one frame and returns the response frame body.
func roundTrip(t *testing.T, c net.Conn, req string) string {
	t.Helper()
	require.NoError(t, frame.WriteFrame(c, []byte(req)))
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	b, err := frame.ReadFrame(c)
	require.NoError(t, err)
	return string(b)
}
