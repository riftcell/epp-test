//go:build unit

package eppsim

import (
	"net"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

const wireSeedYAML = `
contacts:
  - id: regc1
    clID: reg-a
    postalInfo:
      - type: int
        name: Test
        addr: {city: Berlin, cc: DE}
    email: a@example.com
domains:
  - name: seeded.example
    clID: reg-a
    registrant: regc1
`

var (
	rstSvTRIDRe = regexp.MustCompile(`<svTRID>([^<]+)</svTRID>`)
	roidRe      = regexp.MustCompile(`<domain:roid>([^<]+)</domain:roid>`)
)

func firstMatch(t *testing.T, re *regexp.Regexp, s string) string {
	t.Helper()
	m := re.FindStringSubmatch(s)
	require.NotNil(t, m, s)
	return m[1]
}

func wireCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.Seed = mustSeed(t, wireSeedYAML)
	return cfg
}

func TestResetRestoresSeedOverWire(t *testing.T) {
	s := New(wireCfg(t))
	addr := startServer(t, s)
	c := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, c, domInfo("seeded.example", "", "", "I-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domCreate("new.example", "C-1")), `code="1000"`)

	require.NoError(t, s.Reset())
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err := frame.ReadFrame(c)
	require.Error(t, err, "old connection must be closed")

	c2 := dialServer(t, addr)
	loginResp := roundTrip(t, c2, loginAs("reg-a", "pw", "L-2"))
	assert.Contains(t, loginResp, `code="1000"`)
	assert.Contains(t, roundTrip(t, c2, domInfo("new.example", "", "", "I-2")), `code="2303"`)
	assert.Contains(t, roundTrip(t, c2, domInfo("seeded.example", "", "", "I-3")), `code="1000"`)

	// svTRID sequence restarted: same value as a fresh server's first login.
	fresh := New(wireCfg(t))
	fc := dialServer(t, startServer(t, fresh))
	freshLogin := roundTrip(t, fc, loginAs("reg-a", "pw", "L-2"))
	assert.Equal(t, firstMatch(t, rstSvTRIDRe, freshLogin), firstMatch(t, rstSvTRIDRe, loginResp))
}

func TestResetRestoresStrictPasswords(t *testing.T) {
	s := New(strictAuthCfg())
	addr := startServer(t, s)
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "pw-new-value-2", "A-1")), `code="1000"`)
	require.NoError(t, s.Reset())

	c2 := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c2, domLogin("reg-a", "pw-new-value-2", "", "A-2")), `code="2200"`)
	assert.Contains(t, roundTrip(t, c2, domLogin("reg-a", "pw-for-test-a", "", "A-3")), `code="1000"`)
}

func TestResetClockAndCounters(t *testing.T) {
	cfg := wireCfg(t)
	s := New(cfg)
	addr := startServer(t, s)
	_, err := s.Advance(48 * time.Hour)
	require.NoError(t, err)
	c := connAs(t, addr, "reg-a")
	require.Contains(t, roundTrip(t, c, domCreate("one.example", "C-1")), `code="1000"`)
	require.NoError(t, s.Reset())
	assert.Equal(t, cfg.ClockStart, s.Now())

	c2 := connAs(t, addr, "reg-a")
	require.Contains(t, roundTrip(t, c2, domCreate("two.example", "C-2")), `code="1000"`)
	got := firstMatch(t, roidRe, roundTrip(t, c2, domInfo("two.example", "", "", "I-1")))

	other := New(cfg)
	oc := connAs(t, startServer(t, other), "reg-a")
	require.Contains(t, roundTrip(t, oc, domCreate("two.example", "C-2")), `code="1000"`)
	want := firstMatch(t, roidRe, roundTrip(t, oc, domInfo("two.example", "", "", "I-1")))
	assert.Equal(t, want, got)
}

func TestResetRegistrarScopeDropsRegistries(t *testing.T) {
	cfg := wireCfg(t)
	cfg.StateScope = ScopeRegistrar
	s := New(cfg)
	addr := startServer(t, s)
	c := connAs(t, addr, "reg-a")
	require.Contains(t, roundTrip(t, c, domCreate("x.example", "C-1")), `code="1000"`)
	require.NoError(t, s.Reset())

	c2 := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, c2, domInfo("x.example", "", "", "I-1")), `code="2303"`)
	assert.Contains(t, roundTrip(t, c2, domInfo("seeded.example", "", "", "I-2")), `code="1000"`)
}

func TestResetUnderLoadRace(t *testing.T) {
	s := New(wireCfg(t))
	addr := startServer(t, s)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				loadWorker(addr)
			}
		}()
	}
	for i := 0; i < 20; i++ {
		time.Sleep(15 * time.Millisecond)
		require.NoError(t, s.Reset())
	}
	close(stop)
	wg.Wait()

	require.NoError(t, s.Reset())
	require.NoError(t, s.global.CheckInvariants())
	c := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, c, domInfo("seeded.example", "", "", "I-1")), `code="1000"`)
}

// loadWorker runs one login/create/info/logout cycle; any error just ends the cycle (the connection was reset).
func loadWorker(addr string) {
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return
	}
	defer c.Close() //nolint:errcheck // test teardown
	if _, err := frame.ReadFrame(c); err != nil {
		return
	}
	for _, req := range []string{
		loginAs("reg-a", "pw", "L"),
		validContact("wc"+time.Now().Format("150405.000000000")[7:], "K"),
		domCreate("w"+time.Now().Format("150405.000000000")[7:]+".example", "C"),
		domInfo("seeded.example", "", "", "I"),
	} {
		if err := c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return
		}
		if frame.WriteFrame(c, []byte(req)) != nil {
			return
		}
		if _, err := frame.ReadFrame(c); err != nil {
			return
		}
	}
}

func TestResetWithSeedBaseline(t *testing.T) {
	s := New(wireCfg(t))
	addr := startServer(t, s)
	seedB := mustSeed(t, `
contacts:
  - id: regc1
    clID: reg-a
    postalInfo:
      - type: int
        name: Test
        addr: {city: Berlin, cc: DE}
    email: a@example.com
domains:
  - name: other.example
    clID: reg-a
    registrant: regc1
`)
	require.NoError(t, s.ResetWithSeed(seedB))
	require.NoError(t, s.Reset())
	c := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, c, domInfo("other.example", "", "", "I-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domInfo("seeded.example", "", "", "I-2")), `code="2303"`)
}
