//go:build unit

package eppsim

import (
	"net"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nicatDomNS = "http://www.nic.at/xsd/at-ext-domain-1.0"

func nicatSched(value string) string {
	return `<at-ext-domain:delete xmlns:at-ext-domain="` + nicatDomNS + `"><at-ext-domain:scheduledate>` + value + `</at-ext-domain:scheduledate></at-ext-domain:delete>`
}

func nicatDelete(name, ext, clTRID string) string {
	return domDeleteExt(name, ext, clTRID)
}

type nicatDel struct {
	s    *Server
	a    net.Conn
	addr string
}

func newNicatDel(t *testing.T, mut func(*Config)) nicatDel {
	t.Helper()
	cfg := profCfg(t, "nicat")
	if mut != nil {
		mut(&cfg)
	}
	s := New(cfg)
	addr := startServer(t, s)
	return nicatDel{s: s, a: connAs(t, addr, "reg-a"), addr: addr}
}

func (n nicatDel) info(t *testing.T, clTRID string) string {
	t.Helper()
	return roundTrip(t, n.a, domInfo("example.com", "", "", clTRID))
}

func (n nicatDel) toExDate(t *testing.T, extra time.Duration) {
	t.Helper()
	m := regexp.MustCompile(`<domain:exDate>([^<]+)</domain:exDate>`).FindStringSubmatch(n.info(t, "I-ex"))
	require.NotNil(t, m)
	ex, err := time.Parse(time.RFC3339, m[1])
	require.NoError(t, err)
	_, err = n.s.Advance(ex.Sub(n.s.Now()) + extra)
	require.NoError(t, err)
}

func TestNicatScheduledDeleteWire(t *testing.T) {
	n := newNicatDel(t, nil)
	got := roundTrip(t, n.a, nicatDelete("example.com", nicatSched("expiration"), "D-1"))
	assert.Contains(t, got, `code="1000"`)
	info := n.info(t, "I-1")
	assert.Contains(t, info, `s="pendingDelete"`)
	assert.NotContains(t, info, `s="ok"`)

	assert.Contains(t, roundTrip(t, n.a, nicatDelete("example.com", nicatSched("expiration"), "D-2")), `code="2304"`)
	assert.Contains(t, roundTrip(t, n.a, domRenew("example.com", exDateOf(t, info), "1", "y", "R-1")), `code="2304"`)
	b := connAs(t, n.addr, "reg-b")
	assert.Contains(t, roundTrip(t, b, domTransfer("example.com", "request", "pw-ex", "", "", "T-0")), `code="2304"`)

	n.toExDate(t, time.Hour)
	assert.Contains(t, n.info(t, "I-2"), `code="2303"`)
	require.NoError(t, n.s.global.CheckInvariants())
}

func TestNicatScheduledDeleteNowAndPlain(t *testing.T) {
	for name, ext := range map[string]string{"now": nicatSched("now"), "none": ""} {
		t.Run(name, func(t *testing.T) {
			n := newNicatDel(t, nil)
			frame := domDelete("example.com", "D-1")
			if ext != "" {
				frame = nicatDelete("example.com", ext, "D-1")
			}
			assert.Contains(t, roundTrip(t, n.a, frame), `code="1000"`)
			assert.Contains(t, n.info(t, "I-1"), `code="2303"`)
		})
	}
	t.Run("overrides schedule", func(t *testing.T) {
		n := newNicatDel(t, nil)
		require.Contains(t, roundTrip(t, n.a, nicatDelete("example.com", nicatSched("expiration"), "D-1")), `code="1000"`)
		assert.Contains(t, roundTrip(t, n.a, nicatDelete("example.com", nicatSched("now"), "D-2")), `code="1000"`)
		assert.Contains(t, n.info(t, "I-1"), `code="2303"`)
	})
}

func TestNicatScheduledDeleteRefusals(t *testing.T) {
	n := newNicatDel(t, nil)
	send := func(ext string) string { return roundTrip(t, n.a, nicatDelete("example.com", ext, "D")) }
	assert.Contains(t, send(nicatSched("bogus")), `code="2005"`)
	assert.Contains(t, send(nicatSched("")), `code="2005"`)
	assert.Contains(t, send(`<at-ext-domain:delete xmlns:at-ext-domain="`+nicatDomNS+`"/>`), `code="2003"`)
	assert.Contains(t, n.info(t, "I-1"), `code="1000"`, "refusals leave the domain alone")
}

func TestNicatScheduledDeleteBeatsAutorenew(t *testing.T) {
	n := newNicatDel(t, func(c *Config) { c.LifecycleDefaults = true; c.PollEvents = "all" })
	info := n.info(t, "I-0")
	ex := exDateOf(t, info)
	require.Contains(t, roundTrip(t, n.a, nicatDelete("example.com", nicatSched("expiration"), "D-1")), `code="1000"`)
	n.toExDate(t, 0)
	assert.Contains(t, n.info(t, "I-1"), `code="2303"`)
	poll := roundTrip(t, n.a, eppCmd(`<poll op="req"/>`, "P-1"))
	assert.NotContains(t, poll, "auto-renewed", "no autorenew message, exDate was "+ex)
	assert.Contains(t, poll, `code="1300"`)
}

func TestNicatScheduledDeleteStrictServices(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.StrictServices = true
	s := New(cfg)
	addr := startServer(t, s)
	g := dialServerRaw(t, addr)
	assert.NotContains(t, g, "at-ext-domain", "greeting bytes unchanged")
	assert.NotContains(t, g, "at-ext-epp")

	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{domNS}, []string{nicatDomNS}, "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, nicatDelete("example.com", nicatSched("expiration"), "D-1")), `code="1000"`)

	u := dialServer(t, addr)
	require.Contains(t, roundTrip(t, u, loginFull("reg-a", "pw", "", []string{domNS}, nil, "L-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, u, nicatDelete("example.com", nicatSched("now"), "D-2")), `code="2103"`)
}
