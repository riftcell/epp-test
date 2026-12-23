//go:build unit

package epp_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/epp"
)

type lineSink struct {
	mu    sync.Mutex
	lines []string
}

func (s *lineSink) logf(format string, _ ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, strings.TrimSpace(format))
}

func (s *lineSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.lines)
}

// captureGlobalLog redirects the global logger for the test and returns the buffer.
func captureGlobalLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	var mu sync.Mutex
	log.SetOutput(writerFunc(func(p []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return buf.Write(p) }))
	orig := log.Writer()
	t.Cleanup(func() { log.SetOutput(orig) })
	return &buf
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestWithLoggerRoutesAllLines(t *testing.T) {
	global := captureGlobalLog(t)
	sink := &lineSink{}
	sim := epp.NewSimServer(t, epp.WithLogger(sink.logf), epp.WithAdmin(""), epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Positive(t, sink.count())
	assert.Empty(t, global.String())
}

func TestWithLogOutputTimestampPrefix(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	sim := epp.NewSimServer(t, epp.WithLogOutput(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	})))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	mu.Lock()
	defer mu.Unlock()
	assert.Regexp(t, `^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} epp <- login`, buf.String())
}

func TestLoggerLastOptionWins(t *testing.T) {
	first := &lineSink{}
	var buf bytes.Buffer
	var mu sync.Mutex
	w := writerFunc(func(p []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return buf.Write(p) })
	sim := epp.NewSimServer(t, epp.WithLogger(first.logf), epp.WithLogOutput(w))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Zero(t, first.count())
	mu.Lock()
	assert.Contains(t, buf.String(), "epp <- login")
	mu.Unlock()

	second := &lineSink{}
	sim2 := epp.NewSimServer(t, epp.WithLogOutput(w), epp.WithLogger(second.logf))
	c2 := dialSim(t, sim2.Addr(), sim2)
	c2.login()
	assert.Positive(t, second.count())
}

func TestLogSinkDefaultIsGlobalLog(t *testing.T) {
	global := captureGlobalLog(t)
	sim := epp.NewSimServer(t)
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Contains(t, global.String(), "epp <- login")
}

func TestLogSinkSilentAfterCleanup(t *testing.T) {
	var finished, late atomic.Bool
	rec := func(string, ...any) {
		if finished.Load() {
			late.Store(true)
		}
	}
	f := &fakeTB{}
	// Registered first so it runs last.
	f.Cleanup(func() { finished.Store(true) })
	sim := epp.NewSimServer(f, epp.WithLogger(rec), epp.WithAdmin(""))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	require.NoError(t, c.conn.Close())
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
	time.Sleep(100 * time.Millisecond)
	assert.False(t, late.Load(), "sink called after cleanup")
}

func TestSimSessionsAndMetrics(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithAdmin(""), epp.WithSeedYAML([]byte(simSeed)))
	c1 := dialSim(t, sim.Addr(), sim)
	c1.login()
	c2 := dialSim(t, sim.Addr(), sim)
	c2.login()
	c2.mustSend(eppOpen + `<logout/>` + eppClose("o1"))

	require.Eventually(t, func() bool { return sim.Sessions().Active == 1 }, 2*time.Second, 10*time.Millisecond)
	si := sim.Sessions()
	st := si.Registrars["u"]
	assert.Equal(t, uint64(2), st.Logins)
	assert.Equal(t, uint64(1), st.Logouts)

	resp, err := http.Get(sim.AdminURL() + "/sessions") //nolint:noctx // test
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var viaHTTP epp.SessionInfo
	require.NoError(t, json.Unmarshal(body, &viaHTTP))
	assert.Equal(t, si, viaHTTP)

	assert.Contains(t, string(sim.Metrics()), "epp_mock_logins_total")
}

const twoRegSeed = `
contacts:
  - id: con1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: a.example
    clID: reg-a
    registrant: con1
    authInfo: s3cretAuth
`

func TestSimResetRegistrarKeepsOther(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithStateScope("registrar"), epp.WithSeedYAML([]byte(twoRegSeed)))
	a := dialSim(t, sim.Addr(), sim)
	require.Contains(t, a.loginAs("reg-a", domainSvc), `code="1000"`)
	b := dialSim(t, sim.Addr(), sim)
	require.Contains(t, b.loginAs("reg-b", domainSvc), `code="1000"`)

	require.NoError(t, sim.ResetRegistrar("reg-a"))
	assert.Contains(t, b.domainCheck("zzz.example"), `code="1000"`)
	assert.Eventually(t, func() bool { return sim.Sessions().Registrars["reg-a"].Disconnects == 1 },
		2*time.Second, 10*time.Millisecond)
	assert.Zero(t, sim.Sessions().Registrars["reg-b"].Disconnects)

	global := epp.NewSimServer(t)
	assert.ErrorIs(t, global.ResetRegistrar("reg-a"), epp.ErrRegistrarScopeRequired)
}

func TestSimSettleApprovesTransfer(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithTransferWindow(15*time.Second), epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	require.Contains(t, c.loginAs("b", domainSvc), `code="1000"`)
	require.Contains(t, c.transferRequest("a.example", "s3cretAuth"), `code="1001"`)

	_, err := sim.Advance(15 * time.Second)
	require.NoError(t, err)
	require.NoError(t, sim.Settle())

	st, err := sim.State("")
	require.NoError(t, err)
	d, ok := st.Domain("a.example")
	require.True(t, ok)
	assert.Equal(t, "b", d.ClID)
}

func TestSimSetPassword(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithStrictAuth(map[string]string{"reg-a": "old"}))
	require.NoError(t, sim.SetPassword("reg-a", "new"))

	login := func(pw string) string {
		c := dialSim(t, sim.Addr(), sim)
		c.greeting()
		return c.mustSend(eppOpen + `<login><clID>reg-a</clID><pw>` + pw + `</pw><options><version>1.0</version><lang>en</lang></options>` +
			`<svcs>` + domainSvc + `</svcs></login>` + eppClose("l1"))
	}
	assert.Contains(t, login("new"), `code="1000"`)
	assert.NotContains(t, login("old"), `code="1000"`)

	open := epp.NewSimServer(t)
	assert.ErrorIs(t, open.SetPassword("reg-a", "x"), epp.ErrStrictAuthOff)
}
