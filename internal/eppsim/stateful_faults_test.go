//go:build unit

package eppsim

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

func faultAddr(t *testing.T, cfg Config, p fault.FaultProfile) string {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	cfg.Profile = p
	return startServer(t, New(cfg))
}

func TestFaultStatefulLoginAlways(t *testing.T) {
	c := dialServer(t, faultAddr(t, Config{}, fault.FaultProfile{LoginMode: "always"}))
	got := roundTrip(t, c, loginAs("u", "p", "F-1"))
	assert.Contains(t, got, `code="2200"`)
	assert.Contains(t, got, `<msg>Authentication error</msg>`)
	assert.Contains(t, got, `<reason>login refused by fault profile (login-mode)</reason>`)
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
}

func TestFaultStatefulLoginFlap(t *testing.T) {
	c := dialServer(t, faultAddr(t, Config{}, fault.FaultProfile{LoginMode: "flap", LoginFailCount: 2}))
	assert.Contains(t, roundTrip(t, c, loginAs("u", "p", "F-1")), `code="2200"`)
	assert.Contains(t, roundTrip(t, c, loginAs("u", "p", "F-2")), `code="2200"`)
	assert.Contains(t, roundTrip(t, c, loginAs("u", "p", "F-3")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, loginAs("u", "p", "F-4")), `code="2002"`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "F-5")), `code="1000"`)
}

func TestFaultStatefulFlapStrictAuth(t *testing.T) {
	cfg := strictAuthCfg()
	c := dialServer(t, faultAddr(t, cfg, fault.FaultProfile{LoginMode: "flap", LoginFailCount: 2}))
	roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "F-1"))
	roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "F-2"))
	got := roundTrip(t, c, domLogin("reg-a", "wrong", "", "F-3"))
	assert.Contains(t, got, `code="2200"`)
	assert.Contains(t, got, `<reason>invalid clID or password</reason>`)
}

func TestFaultStatefulLoginHang(t *testing.T) {
	c := dialServer(t, faultAddr(t, Config{}, fault.FaultProfile{LoginMode: "hang"}))
	require.NoError(t, frame.WriteFrame(c, []byte(loginAs("u", "p", "F-1"))))
	require.NoError(t, c.SetReadDeadline(time.Now().Add(300*time.Millisecond)))
	_, err := frame.ReadFrame(c)
	var ne net.Error
	require.True(t, errors.As(err, &ne) && ne.Timeout(), "expected timeout, got %v", err)
	assert.Contains(t, roundTrip(t, c, domainInfo("F-2")), `code="2002"`)
}

func TestFaultStatefulLoginDisconnect(t *testing.T) {
	c := dialServer(t, faultAddr(t, Config{}, fault.FaultProfile{LoginMode: "disconnect"}))
	require.NoError(t, frame.WriteFrame(c, []byte(loginAs("u", "p", "F-1"))))
	assert.True(t, readClosed(t, c))
}

func TestFaultStatefulDisconnectAfter(t *testing.T) {
	addr := faultAddr(t, Config{}, fault.FaultProfile{DisconnectAfter: 2})
	c := loggedInConn(t, addr)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "F-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "F-2")), `code="1000"`)
	require.NoError(t, frame.WriteFrame(c, []byte(domCheck("a.example", "F-3"))))
	assert.True(t, readClosed(t, c))
}

func TestFaultStatefulDisconnectAfterCountsRejected(t *testing.T) {
	c := dialServer(t, faultAddr(t, Config{}, fault.FaultProfile{DisconnectAfter: 1}))
	assert.Contains(t, roundTrip(t, c, domainInfo("F-1")), `code="2002"`)
	require.NoError(t, frame.WriteFrame(c, []byte(domCheck("a.example", "F-2"))))
	assert.True(t, readClosed(t, c))
}

func TestFaultStatefulResponseDelay(t *testing.T) {
	c := loggedInConn(t, faultAddr(t, Config{}, fault.FaultProfile{ResponseDelay: "50ms"}))
	start := time.Now()
	got := roundTrip(t, c, domCheck("a.example", "F-1"))
	assert.GreaterOrEqual(t, time.Since(start), 50*time.Millisecond)
	assert.Contains(t, got, `code="1000"`)
}

func TestFaultStatefulMalformedFrame(t *testing.T) {
	c := dialServer(t, faultAddr(t, Config{}, fault.FaultProfile{MalformedFrame: "garbage"}))
	assert.Contains(t, roundTrip(t, c, loginAs("u", "p", "F-1")), `code="1000"`)
	assert.NotContains(t, roundTrip(t, c, domCheck("a.example", "F-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "F-3")), `code="1000"`)
}

func TestFaultStatefulMismatch(t *testing.T) {
	addr := faultAddr(t, Config{}, fault.FaultProfile{FaultMismatch: "domain:create"})
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, objCmd("domain", "create", objBody("domain", "create"), "F-1"))
	assert.Contains(t, got, "mismatch-sentinel.example")
	c2 := dialServer(t, addr)
	got = roundTrip(t, c2, objCmd("domain", "create", objBody("domain", "create"), "F-2"))
	assert.Contains(t, got, `code="2002"`)
	assert.NotContains(t, got, "mismatch-sentinel.example")
}

func TestFaultStatefulMismatchNeverReplacesRejection(t *testing.T) {
	addr := faultAddr(t, Config{StrictServices: true}, fault.FaultProfile{FaultMismatch: "contact:create"})
	c := loggedInConn(t, addr) // logged in declaring only the domain namespace
	got := roundTrip(t, c, objCmd("contact", "create", objBody("contact", "create"), "F-1"))
	assert.Contains(t, got, `code="2307"`)
	assert.NotContains(t, got, "mismatch-sentinel.example")
}

func TestFaultStatefulPerOpMismatchNoTemplate(t *testing.T) {
	p := fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:info", Mismatch: true}}}
	c := loggedInConn(t, faultAddr(t, Config{}, p))
	got := roundTrip(t, c, domainInfo("F-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, "resData")
}

func TestFaultStatefulMismatchPollUnchanged(t *testing.T) {
	profiles := map[string]fault.FaultProfile{
		"fault-mismatch": {FaultMismatch: "poll"},
		"per-op":         {PerOp: []fault.PerOpRule{{Match: "poll", Mismatch: true}}},
	}
	for name, p := range profiles {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, p.ParseDurations())
			s := New(Config{Profile: p})
			addr := startServer(t, s)
			c := loggedInConn(t, addr)
			got := roundTrip(t, c, pollFrame("req", "", "P-1"))
			assert.Contains(t, got, `code="1300"`)
			assert.NotContains(t, got, "mismatch-sentinel")
			m, err := s.Enqueue("u", "hello", "")
			require.NoError(t, err)
			got = roundTrip(t, c, pollFrame("req", "", "P-2"))
			assert.Contains(t, got, `code="1301"`)
			assert.Contains(t, got, m.ID)
			assert.NotContains(t, got, "mismatch-sentinel")
		})
	}
}
