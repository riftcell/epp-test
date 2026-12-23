//go:build unit

package faults_test

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// loginScopedHang makes only the login clID fault-login-hang hang (FAULT-04).
const loginScopedHang = `logins: [fault-login-hang]
login_mode: hang
`

// loginScopeConflict cannot be limited to a login: connect_delay fires before any login is known.
const loginScopeConflict = `logins: [fault-login-hang]
connect_delay: 1s
`

// inlineDisconnect is the same text you would pass in EPP_MOCK_FAULT_PROFILE_YAML (FAULT-05).
const inlineDisconnect = `disconnect_at: post-greeting
`

func TestLoginScopedHang(t *testing.T) {
	p, err := fault.ParseProfile([]byte(loginScopedHang))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))

	// The scoped login gets no response at all.
	conn := dialGreeted(t, sim)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(300*time.Millisecond)))
	require.NoError(t, eppmock.WriteFrame(conn, []byte(loginXML("fault-login-hang"))))
	_, err = eppmock.ReadFrame(conn)
	var ne net.Error
	require.True(t, errors.As(err, &ne) && ne.Timeout(), "want a read timeout, got %v", err)

	// Any other login is untouched.
	_, resp := loginAs(t, sim, "someone-else")
	assert.Contains(t, resp, `code="1000"`)
}

func TestLoginScopeRefusesPreLoginFaults(t *testing.T) {
	_, err := fault.ParseProfile([]byte(loginScopeConflict))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connect_delay")
}

// TestInlineProfileDisconnectAtPostGreeting parses the profile text with the same function the
// mock-epp-server uses for EPP_MOCK_FAULT_PROFILE_YAML and applies it in process.
func TestInlineProfileDisconnectAtPostGreeting(t *testing.T) {
	p, err := fault.ParseProfile([]byte(inlineDisconnect))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))

	conn := dialGreeted(t, sim) // the greeting arrives
	_, err = eppmock.ReadFrame(conn)
	require.Error(t, err) // then the server closes
	var ne net.Error
	assert.False(t, errors.As(err, &ne) && ne.Timeout(), "want EOF or reset, got timeout")
}

func TestInlineProfileRejectsUnknownKey(t *testing.T) {
	_, err := fault.ParseProfile([]byte("disconect_at: post-greeting\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "disconect_at")
}
