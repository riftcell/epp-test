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

func regScopeCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.StateScope = ScopeRegistrar
	return cfg
}

func mkDomain(t *testing.T, c net.Conn, name string) {
	t.Helper()
	require.Contains(t, roundTrip(t, c, objCmd("contact", "create", validContactBody(testRegistrant), "K-"+name)), `code="1000"`)
	require.Contains(t, roundTrip(t, c, domCreate(name, "D-"+name)), `code="1000"`)
}

func TestResetRegistrarIsolation(t *testing.T) {
	s := New(regScopeCfg(t))
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	b := connAs(t, addr, "reg-b")
	mkDomain(t, a, "a1.example")
	mkDomain(t, b, "b1.example")
	clockBefore := s.clock.Now()

	require.NoError(t, s.ResetRegistrar("reg-a"))

	sa, err := s.State("reg-a")
	require.NoError(t, err)
	assert.Empty(t, sa.Domains)
	sb, err := s.State("reg-b")
	require.NoError(t, err)
	assert.Len(t, sb.Domains, 1)
	assert.Equal(t, clockBefore, s.clock.Now())

	got := s.Sessions()
	assert.Equal(t, uint64(1), got.Registrars["reg-a"].Disconnects)
	assert.Equal(t, 0, got.Registrars["reg-a"].Active)
	assert.Equal(t, uint64(0), got.Registrars["reg-b"].Disconnects)
	assert.Equal(t, 1, got.Registrars["reg-b"].Active)

	require.NoError(t, a.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = frame.ReadFrame(a)
	require.Error(t, err)
	assert.Contains(t, roundTrip(t, b, domInfo("b1.example", "", "", "I-1")), `code="1000"`)
}

func TestResetRegistrarRestoresBaseline(t *testing.T) {
	cfg := regScopeCfg(t)
	cfg.Seed = mustSeed(t, wireSeedYAML)
	s := New(cfg)
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	require.Contains(t, roundTrip(t, a, domCreate("new.example", "C-1")), `code="1000"`)
	require.NoError(t, s.ResetRegistrar("reg-a"))
	a2 := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, a2, domInfo("new.example", "", "", "I-1")), `code="2303"`)
	assert.Contains(t, roundTrip(t, a2, domInfo("seeded.example", "", "", "I-2")), `code="1000"`)
}

func TestResetRegistrarNeverLoggedInNoop(t *testing.T) {
	s := New(regScopeCfg(t))
	require.NoError(t, s.ResetRegistrar("ghost"))
	s.regMu.Lock()
	_, ok := s.byClID["ghost"]
	s.regMu.Unlock()
	assert.False(t, ok)
}

func TestResetRegistrarErrors(t *testing.T) {
	g := New(fixedCfg(t))
	assert.True(t, errors.Is(g.ResetRegistrar("a"), ErrRegistrarScopeRequired))
	cfg := fixedCfg(t)
	cfg.StateScope = ScopeConnection
	assert.True(t, errors.Is(New(cfg).ResetRegistrar("a"), ErrRegistrarScopeRequired))
	cfg = regScopeCfg(t)
	cfg.Mode = ModeStateless
	assert.True(t, errors.Is(New(cfg).ResetRegistrar("a"), ErrStateless))
	assert.True(t, errors.Is(New(regScopeCfg(t)).ResetRegistrar(""), ErrNeedRegistrar))
}

func TestResetRegistrarPasswords(t *testing.T) {
	cfg := regScopeCfg(t)
	cfg.Auth = AuthConfig{Strict: true, Users: map[string]string{"reg-a": "pw-for-test-a", "reg-b": "pw-for-test-b"}}
	s := New(cfg)
	addr := startServer(t, s)
	require.NoError(t, s.SetPassword("reg-a", "runtime-pw-a1"))
	require.NoError(t, s.SetPassword("reg-b", "runtime-pw-b1"))
	require.NoError(t, s.ResetRegistrar("reg-a"))

	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, domLogin("reg-a", "runtime-pw-a1", "", "L-1")), `code="2200"`)
	assert.Contains(t, roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "L-2")), `code="1000"`)
	c2 := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c2, domLogin("reg-b", "runtime-pw-b1", "", "L-3")), `code="1000"`)

	// a PUT-added login disappears on its reset
	require.NoError(t, s.SetPassword("reg-z", "added-pw-zzz"))
	require.NoError(t, s.ResetRegistrar("reg-z"))
	c3 := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c3, domLogin("reg-z", "added-pw-zzz", "", "L-4")), `code="2200"`)
}

func TestResetRegistrarKeepsFaultProfile(t *testing.T) {
	s := New(regScopeCfg(t))
	require.NoError(t, s.SetFaultProfile(fault.FaultProfile{ResponseDelay: "1ms-2ms"}))
	require.NoError(t, s.ResetRegistrar("reg-a"))
	assert.Equal(t, "1ms-2ms", s.FaultProfile().ResponseDelay)
}

func TestResetRegistrarRace(t *testing.T) {
	s := New(regScopeCfg(t))
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			if frame.WriteFrame(a, []byte(domCheck("x.example", "R-1"))) != nil {
				return
			}
			if _, err := frame.ReadFrame(a); err != nil {
				return
			}
		}
	}()
	time.Sleep(5 * time.Millisecond)
	require.NoError(t, s.ResetRegistrar("reg-a"))
	// after reset returns, the old session must not answer
	_ = a.SetDeadline(time.Now().Add(2 * time.Second))
	if frame.WriteFrame(a, []byte(domCheck("y.example", "R-2"))) == nil {
		_, err := frame.ReadFrame(a)
		assert.Error(t, err)
	}
	<-done
}
