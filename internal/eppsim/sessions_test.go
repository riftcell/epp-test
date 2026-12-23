//go:build unit

package eppsim

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

func TestSessionsLoginLogout(t *testing.T) {
	s := New(fixedCfg(t))
	addr := startServer(t, s)
	c := connAs(t, addr, "reg-a")
	assert.Equal(t, SessionStats{Logins: 1, Active: 1}, s.Sessions().Registrars["reg-a"])
	assert.Contains(t, roundTrip(t, c, logoutFrame("O-1")), `code="1500"`)
	require.Eventually(t, func() bool {
		return s.Sessions().Registrars["reg-a"] == SessionStats{Logins: 1, Logouts: 1}
	}, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, 0, s.Sessions().Active)
}

func TestSessionsDisconnect(t *testing.T) {
	s := New(fixedCfg(t))
	addr := startServer(t, s)
	c := connAs(t, addr, "reg-a")
	require.NoError(t, c.Close())
	require.Eventually(t, func() bool {
		return s.Sessions().Registrars["reg-a"] == SessionStats{Logins: 1, Disconnects: 1}
	}, 2*time.Second, 5*time.Millisecond)
}

func TestSessionsResetIsSynchronous(t *testing.T) {
	s := New(fixedCfg(t))
	addr := startServer(t, s)
	connAs(t, addr, "reg-a")
	connAs(t, addr, "reg-b")
	require.Equal(t, 2, s.Sessions().Active)
	require.NoError(t, s.Reset())
	got := s.Sessions() // no wait: counters are final when Reset returns
	assert.Equal(t, SessionStats{Logins: 1, Disconnects: 1}, got.Registrars["reg-a"])
	assert.Equal(t, SessionStats{Logins: 1, Disconnects: 1}, got.Registrars["reg-b"])
	assert.Equal(t, 0, got.Active)
}

func TestSessionsUnauthenticatedAndFailedLogin(t *testing.T) {
	s := New(strictAuthCfg())
	addr := startServer(t, s)
	dialServer(t, addr)
	assert.Empty(t, s.Sessions().Registrars)
	assert.Contains(t, string(s.Metrics()), "epp_mock_sessions_active 1")

	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, loginAs("reg-a", "wrong-password", "L-1")), `code="2200"`)
	assert.Empty(t, s.Sessions().Registrars)
}

func TestSessionsStateless(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Mode = ModeStateless
	s := New(cfg)
	addr := startServer(t, s)
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	_, err = frame.ReadFrame(c)
	require.NoError(t, err)
	info := s.Sessions()
	assert.Empty(t, info.Registrars)
	assert.Equal(t, 0, info.Active)
}

func TestCloseConnsForMarksStaleAndFinalises(t *testing.T) {
	s := New(fixedCfg(t))
	addr := startServer(t, s)
	c := connAs(t, addr, "reg-a")
	connAs(t, addr, "reg-b")
	s.mu.Lock()
	s.closeConnsForLocked("reg-a")
	s.mu.Unlock()
	got := s.Sessions()
	assert.Equal(t, SessionStats{Logins: 1, Disconnects: 1}, got.Registrars["reg-a"])
	assert.Equal(t, 1, got.Registrars["reg-b"].Active)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err := frame.ReadFrame(c)
	require.Error(t, err)
}
