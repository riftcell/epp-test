//go:build unit

package rri_test

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/pkg/mock/admin"
	"github.com/riftcell/epp-test/pkg/mock/rri"
)

const simAcc = "DENIC-1000042"

type simConn struct {
	t *testing.T
	c net.Conn
}

func (s simConn) do(body string) string {
	s.t.Helper()
	require.NoError(s.t, rri.WriteRRIFrame(s.c, []byte(body)))
	b, err := rri.ReadRRIFrame(s.c)
	require.NoError(s.t, err)
	return string(b)
}

func dialSim(t *testing.T, addr string) simConn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	t.Cleanup(func() { _ = c.Close() })
	return simConn{t, c}
}

func (s simConn) createDomain(name string) {
	s.t.Helper()
	require.Contains(s.t, s.do("action: CREATE\nobject: contact\nhandle: "+simAcc+"-P1\ntype: PERSON\nname: N\naddress: S 1\npostalcode: 1\ncity: B\ncountrycode: DE\nemail: a@b.de\n"), "RESULT: success")
	require.Contains(s.t, s.do("action: CREATE\nobject: contact\nhandle: "+simAcc+"-R1\ntype: REQUEST\n"), "RESULT: success")
	require.Contains(s.t, s.do("action: CREATE\nobject: domain\ndomain: "+name+"\nholder: "+simAcc+"-P1\nnserver: ns1.example.net\nnserver: ns2.example.net\n"), "RESULT: success")
}

func TestSimServerOpenLogin(t *testing.T) {
	srv := rri.NewSimServer(t)
	c := dialSim(t, srv.Addr())
	assert.Contains(t, c.do("action: LOGIN\nuser: anyone\npassword: x\n"), "RESULT: success")
	assert.Contains(t, c.do("action: CHECK\ndomain: free.de\n"), "RESULT: success")
	assert.Empty(t, srv.AdminURL())
}

func TestSimServerStrictLogin(t *testing.T) {
	srv := rri.NewSimServer(t, rri.WithUsers(map[string]string{simAcc: "pw"}))
	c := dialSim(t, srv.Addr())
	assert.Contains(t, c.do("action: LOGIN\nuser: "+simAcc+"\npassword: pw\n"), "RESULT: failed")
	assert.Contains(t, c.do("action: LOGIN\nuser: "+simAcc+"\npassword: "+md5HexTest("pw")+"\n"), "RESULT: success")
}

func TestSimServerTLS(t *testing.T) {
	srv := rri.NewSimServer(t, rri.WithTLS())
	conn, err := tls.Dial("tcp", srv.Addr(), &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed test cert
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	require.NoError(t, rri.WriteRRIFrame(conn, []byte("action: LOGIN\nuser: u\npassword: x\n")))
	b, err := rri.ReadRRIFrame(conn)
	require.NoError(t, err)
	assert.Contains(t, string(b), "RESULT: success")
}

func TestSimServerPresetWindows(t *testing.T) {
	check := func(t *testing.T, opts ...rri.SimOption) (inRedemption string) {
		srv := rri.NewSimServer(t, append(opts, rri.WithClockStart(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)))...)
		c := dialSim(t, srv.Addr())
		c.do("action: LOGIN\nuser: " + simAcc + "\npassword: x\n")
		c.createDomain("example.de")
		require.Contains(t, c.do("action: DELETE\nobject: domain\ndomain: example.de\n"), "RESULT: success")
		_, err := srv.AdvanceBy("25h")
		require.NoError(t, err)
		return c.do("action: CHECK\ndomain: example.de\n")
	}
	// denic-test: redemption 24h, so a domain deleted 25h ago is gone and free again.
	assert.Contains(t, check(t, rri.WithPreset("denic-test")), "free")
	// explicit redemption wins over the preset.
	assert.NotContains(t, check(t, rri.WithPreset("denic-test"), rri.WithRedemption(72*time.Hour)), "Status: free")
}

func TestSimServerAdminRoundTrip(t *testing.T) {
	srv := rri.NewSimServer(t, rri.WithAdmin("tok"))
	require.NotEmpty(t, srv.AdminURL())
	cl := admin.New(srv.AdminURL(), "tok")
	ctx := context.Background()
	require.NoError(t, cl.Healthz(ctx))
	c := dialSim(t, srv.Addr())
	c.do("action: LOGIN\nuser: " + simAcc + "\npassword: x\n")
	c.createDomain("example.de")
	st, err := cl.State(ctx, "")
	require.NoError(t, err)
	assert.Contains(t, string(st), "example.de")
	require.NoError(t, cl.SetPolicy(ctx, []string{"bad.example.net"}, nil))
	_, err = cl.AdvanceBy(ctx, "24h")
	require.NoError(t, err)
	require.NoError(t, cl.Reset(ctx))
	st, err = cl.State(ctx, "")
	require.NoError(t, err)
	assert.NotContains(t, string(st), "example.de")
	bad := admin.New(srv.AdminURL(), "wrong")
	assert.Error(t, bad.Reset(ctx))
}

func TestSimServerMismatchOptionOrderIndependent(t *testing.T) {
	srv := rri.NewSimServer(t, rri.WithFaultMismatch("*"), rri.WithFaultProfile(fault.FaultProfile{}))
	c := dialSim(t, srv.Addr())
	c.do("action: LOGIN\nuser: u\npassword: x\n")
	assert.Contains(t, c.do("action: CHECK\ndomain: example.de\n"), "mismatch-example.de")
}

func TestSimServerSeedAndControl(t *testing.T) {
	seedYAML := []byte("version: 1\nnow: 2027-01-01T00:00:00Z\n")
	srv := rri.NewSimServer(t, rri.WithSeedYAML(seedYAML), rri.WithFailingDomains("boom.de"))
	_, err := srv.Advance(time.Hour)
	require.NoError(t, err)
	assert.Equal(t, 2027, srv.Now().Year())
	require.NoError(t, srv.ResetWithSeed(seedYAML))
	require.NoError(t, srv.Settle())
	_, err = srv.SetClock(time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	st, err := srv.State()
	require.NoError(t, err)
	assert.NotEmpty(t, st)
	require.NoError(t, srv.SetPolicy(nil, nil))
	require.NoError(t, srv.Reset())
}
