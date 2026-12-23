//go:build unit

package rri_test

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

// rawConn is a bare framed connection for requests go-rriclient cannot build (extra keywords, pre-login commands).
type rawConn struct {
	t *testing.T
	c net.Conn
}

func dialRaw(t *testing.T, srv *rrimock.SimServer) *rawConn {
	t.Helper()
	c, err := net.Dial("tcp", srv.Addr())
	require.NoError(t, err)
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	t.Cleanup(func() { _ = c.Close() })
	return &rawConn{t: t, c: c}
}

func (r *rawConn) do(body string) string {
	r.t.Helper()
	require.NoError(r.t, rrimock.WriteRRIFrame(r.c, []byte(body)))
	b, err := rrimock.ReadRRIFrame(r.c)
	require.NoError(r.t, err)
	return string(b)
}

func (r *rawConn) login(user, pw string) string {
	return r.do("action: LOGIN\nuser: " + user + "\npassword: " + pw + "\n")
}

func parse(t *testing.T, s string) *gorri.Response {
	t.Helper()
	r, err := gorri.ParseResponseKV(s)
	require.NoError(t, err, s)
	return r
}

const viewSeed = `
version: 1
now: 2026-01-01T00:00:00Z
contacts:
  - {handle: DENIC-1000042-P1, regacc: DENIC-1000042, type: PERSON, name: Holder Name, address: [S 1], postalcode: "12345", city: Berlin, countrycode: DE, email: [a@example.de]}
domains:
  - name: example.de
    regacc: DENIC-1000042
    holders: [DENIC-1000042-P1]
    nservers: [{host: ns1.example.net}, {host: ns2.example.net}]
    status: connect
    created: 2026-01-01T00:00:00Z
    changed: 2026-01-01T00:00:00Z
    authinfo2: {code: s3cret, expires: 2026-02-01T00:00:00Z}
`

func TestOracleInfoViews(t *testing.T) {
	srv := newSim(t, rrimock.WithSeedYAML([]byte(viewSeed)))
	a := newClient(t, srv, accA)
	b := newClient(t, srv, accB)

	own := send(t, a, gorri.NewInfoDomainQuery("example.de"))
	requireOK(t, own)
	require.Len(t, own.Entities(), 1)
	assert.Equal(t, "DENIC-1000042-P1", own.Entities()[0].FirstField("Handle"))

	foreign := send(t, b, gorri.NewInfoDomainQuery("example.de"))
	requireOK(t, foreign)
	assert.Equal(t, "DENIC-1000042", foreign.FirstField("RegAccId"))
	assert.Equal(t, "connect", foreign.FirstField("Status"))
	assert.Empty(t, foreign.Field("Nserver"))
	for _, e := range foreign.Entities() {
		assert.Empty(t, e.Fields(), "foreign view shows no holder data")
	}
	assert.NotContains(t, foreign.String(), "HANDLE")

	rb := dialRaw(t, srv)
	requireOK(t, parse(t, rb.login(regAccName(accB), md5hex("pw"))))
	withAuth := parse(t, rb.do("action: INFO\nobject: domain\ndomain: example.de\nauthinfo: s3cret\n"))
	requireOK(t, withAuth)
	assert.Contains(t, withAuth.String(), "Holder Name")
	assert.NotContains(t, withAuth.String(), "HANDLE")

	wrong := parse(t, rb.do("action: INFO\nobject: domain\ndomain: example.de\nauthinfo: nope\n"))
	assert.NotContains(t, wrong.String(), "Holder Name")

	chk := send(t, b, gorri.NewCheckDomainQuery("example.de"))
	assert.Equal(t, "true", chk.FirstField("AuthInfo"))
}

func TestOracleContactRules(t *testing.T) {
	srv := newSim(t)
	a := newClient(t, srv, accA)
	b := newClient(t, srv, accB)
	h := gorri.NewDenicHandle(accA, "P1")

	assert.Equal(t, "free", send(t, a, gorri.NewCheckHandleQuery(h)).FirstField("Status"))
	mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
	assert.Equal(t, "exists", send(t, a, gorri.NewCheckHandleQuery(h)).FirstField("Status"))

	requireFail(t, createDomain(t, b, "example.de", h, okNS), 63200020603)

	info := send(t, b, gorri.NewInfoHandleQuery(h))
	requireOK(t, info)
	assert.Equal(t, h.String(), info.FirstField("Handle"))
	assert.Equal(t, "PERSON", info.FirstField("Type"))
	assert.Empty(t, info.FirstField("Name"))
	assert.Empty(t, info.FirstField("Email"))
}

func TestOracleLoginModes(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		srv := newSim(t)
		c, err := gorri.NewClient(srv.Addr(), &gorri.ClientConfig{TLSDialHandler: plainDial})
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() })
		require.NoError(t, c.Login("anyone-at-all", "whatever"))
	})
	t.Run("strict", func(t *testing.T) {
		srv := newSim(t, rrimock.WithUsers(map[string]string{regAccName(accA): "pw"}))
		bad, err := gorri.NewClient(srv.Addr(), &gorri.ClientConfig{TLSDialHandler: plainDial})
		require.NoError(t, err)
		t.Cleanup(func() { _ = bad.Close() })
		require.Error(t, bad.Login(regAccName(accA), md5hex("wrong")))

		raw := dialRaw(t, srv)
		resp := parse(t, raw.login(regAccName(accA), md5hex("wrong")))
		assert.False(t, resp.IsSuccessful())
		assert.Contains(t, msgIDs(resp), int64(83000000010))

		_ = newClient(t, srv, accA) // right password works
	})
	t.Run("command before login", func(t *testing.T) {
		srv := newSim(t)
		raw := dialRaw(t, srv)
		resp := parse(t, raw.do("action: CHECK\nobject: domain\ndomain: example.de\n"))
		assert.False(t, resp.IsSuccessful())
		assert.Contains(t, msgIDs(resp), int64(83000000010))
	})
}

func TestOracleAdminRoundTrip(t *testing.T) {
	srv := newSim(t, rrimock.WithAdmin("tok"))
	ctx := context.Background()
	ad := admin.New(srv.AdminURL(), "tok")
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	requireOK(t, createDomain(t, c, "example.de", h, okNS))

	s1, err := ad.State(ctx, "")
	require.NoError(t, err)
	require.NoError(t, ad.Reset(ctx))
	empty, err := ad.State(ctx, "")
	require.NoError(t, err)
	assert.NotContains(t, string(empty), "example.de")
	assert.Equal(t, "free", domainStatus(t, c, "example.de"))

	require.NoError(t, ad.ResetWithSeed(ctx, s1))
	s2, err := ad.State(ctx, "")
	require.NoError(t, err)
	assert.JSONEq(t, string(s1), string(s2))
	assert.Equal(t, "connect", domainStatus(t, c, "example.de"))

	require.NoError(t, ad.SetPolicy(ctx, []string{"ns.bad.example"}, nil))
	r := createDomain(t, c, "policydom.de", h, []string{"ns.bad.example", "ns2.example.net"})
	requireOK(t, r)
	assert.Equal(t, "failed", domainStatus(t, c, "policydom.de"))

	resp, err := http.Get(srv.AdminURL() + "/state") //nolint:noctx // test of auth rejection
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestOracleFaultMismatch(t *testing.T) {
	check := func(t *testing.T, srv *rrimock.SimServer) (chk, info, fail, create *gorri.Response) {
		c := newClient(t, srv, accA)
		h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
		create = createDomain(t, c, "example.de", h, okNS)
		fail = createDomain(t, c, "example.de", h, okNS)
		return send(t, c, gorri.NewCheckDomainQuery("example.de")), send(t, c, gorri.NewInfoDomainQuery("example.de")), fail, create
	}
	t.Run("set", func(t *testing.T) {
		chk, info, fail, create := check(t, newSim(t, rrimock.WithFaultMismatch("domain:info")))
		assert.Equal(t, "mismatch-example.de", info.FirstField("Domain"))
		assert.Equal(t, "example.de", chk.FirstField("Domain"))
		requireOK(t, create)
		requireFail(t, fail, 63310062004)
		assert.Equal(t, "connect", info.FirstField("Status"))
	})
	t.Run("unset", func(t *testing.T) {
		chk, info, fail, create := check(t, newSim(t))
		for _, r := range []*gorri.Response{chk, info, fail, create} {
			assert.NotContains(t, r.String(), "mismatch-")
		}
	})
}

func TestOracleSanitiser(t *testing.T) {
	srv := newSim(t)
	raw := dialRaw(t, srv)
	requireOK(t, parse(t, raw.login(regAccName(accA), md5hex("pw"))))
	out := raw.do("action: CHECK\nobject: domain\ndomain: a.de\r\nERROR: 1 x\n")
	resp := parse(t, out)
	assert.Len(t, resp.Field("Result"), 1)
	for _, line := range strings.Split(out, "\n") {
		assert.NotEqual(t, "ERROR: 1 x", strings.TrimRight(line, "\r"), "injected line must not appear: %q", out)
	}
	assert.LessOrEqual(t, strings.Count(out, "\nERROR:"), 1)
}
