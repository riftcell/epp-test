//go:build unit

package eppsim

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

func limitsServer(t *testing.T, l Limits) string {
	t.Helper()
	return startServer(t, New(Config{Limits: l, Mode: ModeStateless}))
}

func TestDefaultLimits(t *testing.T) {
	l := DefaultLimits()
	assert.Equal(t, Limits{IdleTimeout: 5 * time.Minute, MaxSessions: 256, MaxObjects: 100000, MaxQueue: 10000, MaxCheckNames: 100, MaxDSRecords: 8}, l)
	assert.NoError(t, l.Validate())
}

func TestLimitsValidate(t *testing.T) {
	good := DefaultLimits()

	bad := good
	bad.IdleTimeout = -time.Second
	require.Error(t, bad.Validate())
	assert.Contains(t, bad.Validate().Error(), "idle timeout")

	bad = good
	bad.MaxSessions = 0
	assert.Contains(t, bad.Validate().Error(), "max sessions")

	bad = good
	bad.MaxCheckNames = 0
	assert.Contains(t, bad.Validate().Error(), "max check names")

	bad = good
	bad.MaxDSRecords = 0
	assert.Contains(t, bad.Validate().Error(), "max ds records")

	ok := good
	ok.IdleTimeout = 0
	assert.NoError(t, ok.Validate())
}

func TestIdleTimeoutClosesSilentConnection(t *testing.T) {
	addr := limitsServer(t, Limits{IdleTimeout: 150 * time.Millisecond})
	c := dialServer(t, addr)
	start := time.Now()
	require.True(t, readClosed(t, c))
	el := time.Since(start)
	assert.GreaterOrEqual(t, el, 140*time.Millisecond)
	assert.Less(t, el, time.Second)
}

func TestIdleTimeoutKeepsActiveConnection(t *testing.T) {
	addr := limitsServer(t, Limits{IdleTimeout: 150 * time.Millisecond})
	c := dialServer(t, addr)
	for i := 0; i < 6; i++ {
		time.Sleep(80 * time.Millisecond)
		assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
	}
}

func TestIdleTimeoutPartialFrameCounts(t *testing.T) {
	addr := limitsServer(t, Limits{IdleTimeout: 150 * time.Millisecond})
	c := dialServer(t, addr)
	_, err := c.Write([]byte{0, 0, 0, 104}) // header of a 100-byte payload, then stall
	require.NoError(t, err)
	require.True(t, readClosed(t, c))
}

func TestIdleTimeoutDisabled(t *testing.T) {
	addr := limitsServer(t, Limits{})
	c := dialServer(t, addr)
	time.Sleep(300 * time.Millisecond)
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
}

func TestSessionCap(t *testing.T) {
	addr := limitsServer(t, Limits{MaxSessions: 2})
	a := dialServer(t, addr)
	_ = dialServer(t, addr)

	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	require.NoError(t, c.SetReadDeadline(time.Now().Add(time.Second)))
	_, err = frame.ReadFrame(c)
	require.Error(t, err, "third connection must not get a greeting")

	require.NoError(t, a.Close())
	require.Eventually(t, func() bool {
		d, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		defer d.Close() //nolint:errcheck // test teardown
		if d.SetReadDeadline(time.Now().Add(500*time.Millisecond)) != nil {
			return false
		}
		_, err = frame.ReadFrame(d)
		return err == nil
	}, 2*time.Second, 50*time.Millisecond)
}

const (
	policyErr = `<result code="2306"><msg>Parameter value policy error</msg></result>`
)

func checkFrames(n int) map[string]string {
	rep := func(f string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, f, i)
		}
		return b.String()
	}
	wrap := func(tag, decl, body string) string {
		return eppCmd("<check><"+tag+" "+decl+">"+body+"</"+tag+"></check>", "CK-1")
	}
	return map[string]string{
		"domain:": wrap("domain:check", `xmlns:domain="`+domNS+`"`, rep("<domain:name>n%d.example</domain:name>")),
		"d:":      wrap("d:check", `xmlns:d="`+domNS+`"`, rep("<d:name>n%d.example</d:name>")),
		"default": wrap("check", `xmlns="`+domNS+`"`, rep("<name>n%d.example</name>")),
		"contact": wrap("c:check", `xmlns:c="`+conNS+`"`, rep("<c:id>id%d</c:id>")),
		"host":    wrap("h:check", `xmlns:h="`+hostNS+`"`, rep("<h:name>h%d.example</h:name>")),
		"legacy":  eppCmd("<check><domain:check>"+rep("<domain:name>n%d.example</domain:name>")+"</domain:check></check>", "CK-1"),
	}
}

func TestMaxCheckNames(t *testing.T) {
	addr := limitsServer(t, Limits{MaxCheckNames: 3})
	c := dialServer(t, addr)

	ok := roundTrip(t, c, checkFrames(3)["domain:"])
	assert.Contains(t, ok, `code="1000"`)
	assert.Contains(t, ok, "chkData")

	for name, req := range checkFrames(4) {
		resp := roundTrip(t, c, req)
		assert.Contains(t, resp, policyErr, name)
		assert.Contains(t, resp, "<clTRID>CK-1</clTRID>", name)
	}

	info := roundTrip(t, c, objCmd("domain", "info", `<domain:name>a.example</domain:name>`, "IN-1"))
	assert.Contains(t, info, `code="1000"`)
}

func TestMaxCheckNamesDefault(t *testing.T) {
	addr := limitsServer(t, DefaultLimits())
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, checkFrames(100)["domain:"]), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, checkFrames(101)["domain:"]), policyErr)
}
