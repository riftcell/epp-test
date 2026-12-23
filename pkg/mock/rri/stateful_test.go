//go:build unit

package rri

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

const stAcc = "DENIC-1000042"

type stClient struct {
	t    *testing.T
	conn net.Conn
}

func startStateful(t *testing.T, cfg StatefulConfig) (*Stateful, *stClient) {
	t.Helper()
	cfg.Logf = func(string, ...any) {}
	s, err := NewStateful(cfg)
	require.NoError(t, err)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			assert.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Error("Serve did not return")
		}
	})
	return s, dialSt(t, ln.Addr().String())
}

func dialSt(t *testing.T, addr string) *stClient {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	t.Cleanup(func() { _ = c.Close() })
	return &stClient{t: t, conn: c}
}

func (c *stClient) send(pairs ...string) {
	var b strings.Builder
	for i := 0; i+1 < len(pairs); i += 2 {
		b.WriteString(pairs[i] + ": " + pairs[i+1] + "\n")
	}
	require.NoError(c.t, WriteRRIFrame(c.conn, []byte(b.String())))
}

func (c *stClient) recv() string {
	b, err := ReadRRIFrame(c.conn)
	require.NoError(c.t, err)
	return string(b)
}

func (c *stClient) do(pairs ...string) string {
	c.send(pairs...)
	return c.recv()
}

func (c *stClient) login() string {
	return c.do("action", "LOGIN", "user", stAcc, "password", "x")
}

func (c *stClient) expectClosed() {
	_, err := ReadRRIFrame(c.conn)
	require.Error(c.t, err)
}

func (c *stClient) seedDomain(name string) {
	c.t.Helper()
	require.Contains(c.t, c.do("action", "CREATE", "object", "contact", "handle", stAcc+"-P1", "type", "PERSON", "name", "N",
		"address", "Street 1", "postalcode", "12345", "city", "Berlin", "countrycode", "DE", "email", "a@b.de"), "RESULT: success")
	require.Contains(c.t, c.do("action", "CREATE", "object", "contact", "handle", stAcc+"-R1", "type", "REQUEST"), "RESULT: success")
	require.Contains(c.t, c.do("action", "CREATE", "object", "domain", "domain", name, "holder", stAcc+"-P1",
		"nserver", "ns1.example.net", "nserver", "ns2.example.net"), "RESULT: success")
}

func TestStatefulFlow(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{})
	assert.Contains(t, c.do("action", "CHECK", "domain", "example.de"), "RESULT: failed")
	assert.Contains(t, c.login(), "RESULT: success")
	c.seedDomain("example.de")
	info := c.do("action", "INFO", "domain", "example.de")
	assert.Contains(t, info, "RESULT: success")
	assert.Contains(t, info, "Domain: example.de")
	assert.Contains(t, c.do("action", "LOGOUT"), "RESULT: success")
	c.expectClosed()
}

func TestStatefulSTIDIsDecimalRegistryCounter(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{})
	assert.Contains(t, c.login(), "STID: 1\n")
	assert.Contains(t, c.do("action", "CHECK", "domain", "a.de"), "STID: 2\n")
}

func TestStatefulStrictLogin(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{Users: map[string]string{stAcc: md5Hex("pw")}})
	assert.Contains(t, c.do("action", "LOGIN", "user", stAcc, "password", "bad"), "RESULT: failed")
	assert.Contains(t, c.do("action", "LOGIN", "user", stAcc, "password", md5Hex("pw")), "RESULT: success")
}

func TestStatefulFaultLoginAlways(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{LoginMode: "always"}})
	assert.Contains(t, c.login(), "RESULT: failed")
}

func TestStatefulFaultDisconnectAfter(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{DisconnectAfter: 1}})
	c.login()
	assert.Contains(t, c.do("action", "CHECK", "domain", "a.de"), "RESULT: success")
	c.send("action", "CHECK", "domain", "b.de")
	c.expectClosed()
}

func TestStatefulFaultResponseDelay(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{ResponseDelay: "150ms"}})
	c.login()
	start := time.Now()
	c.do("action", "CHECK", "domain", "a.de")
	assert.GreaterOrEqual(t, time.Since(start), 140*time.Millisecond)
}

func TestStatefulFaultMalformedFrame(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{MalformedFrame: "zero_length"}})
	c.login()
	c.send("action", "CHECK", "domain", "a.de")
	var hdr [4]byte
	_, err := io.ReadFull(c.conn, hdr[:])
	require.NoError(t, err)
	assert.Equal(t, uint32(0), binary.BigEndian.Uint32(hdr[:]))
}

func TestStatefulFaultSplitWrites(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{SplitWrites: "3,1ms"}})
	assert.Contains(t, c.login(), "RESULT: success")
}

func TestStatefulMismatchInfoOnly(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{FaultMismatch: "domain:info"}})
	c.login()
	c.seedDomain("example.de")
	assert.Contains(t, c.do("action", "INFO", "domain", "example.de"), "Domain: mismatch-example.de")
	assert.Contains(t, c.do("action", "CHECK", "domain", "example.de"), "Domain: example.de")
}

func TestStatefulMismatchWildcards(t *testing.T) {
	for _, sel := range []string{"*", "domain:*"} {
		_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{FaultMismatch: sel}})
		c.login()
		assert.Contains(t, c.do("action", "CHECK", "domain", "example.de"), "mismatch-example.de", sel)
	}
}

func TestStatefulMismatchLeavesCreateUnchanged(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{FaultProfile: fault.FaultProfile{FaultMismatch: "*"}})
	c.login()
	resp := c.do("action", "CREATE", "object", "contact", "handle", stAcc+"-R1", "type", "REQUEST")
	assert.Contains(t, resp, "RESULT: success")
	assert.NotContains(t, resp, "mismatch-")
}

func TestStatefulOversizedFrameCloses(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{MaxFrame: 64})
	require.NoError(t, WriteRRIFrame(c.conn, []byte("action: CHECK\ndomain: "+strings.Repeat("a", 200)+".de\n")))
	c.expectClosed()
}

func TestStatefulControlCharsNotInjected(t *testing.T) {
	_, c := startStateful(t, StatefulConfig{})
	c.login()
	resp := c.do("action", "CHECK", "domain", "evil.de\rInjected: yes\r\nRESULT: failed")
	br := bufio.NewScanner(strings.NewReader(resp))
	n := 0
	for br.Scan() {
		if strings.HasPrefix(br.Text(), "RESULT:") {
			n++
		}
		assert.False(t, strings.HasPrefix(br.Text(), "Injected:"), resp)
	}
	assert.Equal(t, 1, n, resp)
}

func TestStatefulControl(t *testing.T) {
	s, c := startStateful(t, StatefulConfig{ClockStart: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)})
	c.login()
	c.seedDomain("example.de")
	st, err := s.State()
	require.NoError(t, err)
	assert.Contains(t, string(st), "example.de")
	require.NoError(t, s.SetPolicy([]string{"bad.example.net"}, nil))
	now, err := s.AdvanceBy("24h")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), now)
	require.NoError(t, s.Settle())
	require.NoError(t, s.Reset())
	st, err = s.State()
	require.NoError(t, err)
	assert.NotContains(t, string(st), "example.de")
	_, err = s.SetClock(time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, 2028, s.Now().Year())
	assert.Error(t, s.ResetWithSeed([]byte("not: [valid")))
}

func TestStatefulMetricsScrape(t *testing.T) {
	s, c := startStateful(t, StatefulConfig{})
	require.Contains(t, c.login(), "RESULT: success")
	require.Contains(t, c.do("action", "CHECK", "domain", "example.de"), "RESULT: success")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	as := s.ServeAdminListener(ln, "tok")
	t.Cleanup(func() { _ = as.Shutdown(context.Background()) })

	get := func(auth bool) (int, string) {
		req, err := http.NewRequest(http.MethodGet, "http://"+as.Addr()+"/metrics", nil)
		require.NoError(t, err)
		if auth {
			req.Header.Set("Authorization", "Bearer tok")
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, string(b)
	}
	code, _ := get(false)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, body := get(true)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `rri_mock_commands_total{action="check",result="success"} 1`)
	assert.Contains(t, body, `rri_mock_command_duration_seconds_count{action="check",result="success"} 1`)
	assert.Contains(t, body, `rri_mock_logins_total{result="success"} 1`)
	assert.Contains(t, body, "rri_mock_connections_total 1")
	assert.Contains(t, body, "rri_mock_sessions_active 1")
}

func TestNewStatefulErrors(t *testing.T) {
	_, err := NewStateful(StatefulConfig{Preset: "nope"})
	assert.Error(t, err)
	_, err = NewStateful(StatefulConfig{SeedYAML: []byte("bogus: true")})
	assert.Error(t, err)
	_, err = NewStateful(StatefulConfig{MaxFrame: -1})
	assert.Error(t, err)
}
