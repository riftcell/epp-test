//go:build unit

package rri_test

import (
	"context"
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

const adminTok = "oracle-token"

// authSetup returns a sim with admin API, a client for RegAcc A that owns example.de and a client for RegAcc B
// with a holder contact for the takeover.
type authEnv struct {
	srv    *rrimock.SimServer
	a, b   *gorri.Client
	hb     gorri.DenicHandle
	admin  *adminclient.Client
	domain string
}

func newAuthEnv(t *testing.T, opts ...rrimock.SimOption) *authEnv {
	t.Helper()
	srv := newSim(t, append([]rrimock.SimOption{rrimock.WithAdmin(adminTok)}, opts...)...)
	a := newClient(t, srv, accA)
	b := newClient(t, srv, accB)
	ha := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
	hb := mkContact(t, b, accB, "P1", gorri.ContactTypePerson)
	requireOK(t, createDomain(t, a, "example.de", ha, okNS))
	return &authEnv{srv: srv, a: a, b: b, hb: hb, admin: adminclient.New(srv.AdminURL(), adminTok), domain: "example.de"}
}

func (e *authEnv) chprov(t *testing.T, c *gorri.Client, code string) *gorri.Response {
	t.Helper()
	return send(t, c, gorri.NewChangeProviderQuery(e.domain, code, gorri.DomainData{HolderHandles: []gorri.DenicHandle{e.hb}, NameServers: okNS}))
}

func (e *authEnv) authInfo2(t *testing.T, c *gorri.Client) string {
	t.Helper()
	requireOK(t, send(t, c, gorri.NewCreateAuthInfo2Query(e.domain)))
	ai, err := e.admin.RRIAuthInfo2(context.Background(), e.domain)
	require.NoError(t, err)
	require.NotEmpty(t, ai.Code)
	return ai.Code
}

func queueTypesOf(t *testing.T, c *gorri.Client, msgType string) *gorri.Response {
	t.Helper()
	r := send(t, c, gorri.NewQueueReadQuery(msgType))
	requireOK(t, r)
	return r
}

func TestOracleAuthInfo1Chprov(t *testing.T) {
	e := newAuthEnv(t)
	requireOK(t, send(t, e.a, gorri.NewCreateAuthInfo1Query(e.domain, "plain-secret", t0.AddDate(0, 0, 10))))
	requireFail(t, e.chprov(t, e.b, "wrong"), 63370088701)
	requireOK(t, e.chprov(t, e.b, "plain-secret"))
	// The code is consumed.
	requireFail(t, e.chprov(t, e.a, "plain-secret"), 63370088701)
}

func TestOracleAuthInfo1Expiry(t *testing.T) {
	e := newAuthEnv(t)
	requireOK(t, send(t, e.a, gorri.NewCreateAuthInfo1Query(e.domain, "plain-secret", t0.AddDate(0, 0, 5))))
	advance(t, e.srv, "744h") // 31 days
	requireFail(t, e.chprov(t, e.b, "plain-secret"), 63370088701)
	r := queueTypesOf(t, e.a, "authinfoexpire")
	assert.Equal(t, "authinfoexpire", r.FirstField("Msgtype"))
	assert.Equal(t, e.domain, r.FirstField("Domain"))
}

func TestOracleAuthInfo2Chprov(t *testing.T) {
	e := newAuthEnv(t)
	code := e.authInfo2(t, e.a)
	requireFail(t, send(t, e.a, gorri.NewCreateAuthInfo2Query(e.domain)), 63393068704)
	n := queueTypesOf(t, e.a, "authinfo2notify")
	assert.Equal(t, "authinfo2notify", n.FirstField("Msgtype"))
	requireOK(t, e.chprov(t, e.b, code))
	// Takeover queues a chprovauthinfo for the losing RegAcc.
	r := queueTypesOf(t, e.a, "chprovauthinfo")
	assert.Equal(t, "chprovauthinfo", r.FirstField("Msgtype"))
	assert.NotEmpty(t, r.FirstField("Chprov-to"))
	assert.NotEmpty(t, r.FirstField("Chprov-from"))
}

func TestOracleRedemptionOnlyAuthInfo2(t *testing.T) {
	e := newAuthEnv(t)
	requireOK(t, send(t, e.a, gorri.NewCreateAuthInfo1Query(e.domain, "plain-secret", t0.AddDate(0, 0, 20))))
	requireOK(t, send(t, e.a, gorri.NewDeleteDomainQuery(e.domain)))
	require.Equal(t, "redemptionPeriod", domainStatus(t, e.a, e.domain))
	requireFail(t, e.chprov(t, e.b, "plain-secret"), 63370088701)
	code := e.authInfo2(t, e.a)
	requireOK(t, e.chprov(t, e.b, code))
}

func TestOracleTransitTakeover(t *testing.T) {
	e := newAuthEnv(t)
	requireOK(t, send(t, e.a, gorri.NewTransitDomainQuery(e.domain, true)))
	code := e.authInfo2(t, e.b)
	requireOK(t, e.chprov(t, e.b, code))
	// The previous sponsor is not notified of a DENIC-administered takeover as sponsor, but B now owns it.
	info := send(t, e.b, gorri.NewInfoDomainQuery(e.domain))
	requireOK(t, info)
	assert.Equal(t, okNS, info.Field("Nserver"))
}
