//go:build unit

package rri_test

import (
	"testing"
	"time"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

const (
	accA = 1000042
	accB = 1000043
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func advance(t *testing.T, srv *rrimock.SimServer, spec string) {
	t.Helper()
	_, err := srv.AdvanceBy(spec)
	require.NoError(t, err)
}

func newSim(t *testing.T, opts ...rrimock.SimOption) *rrimock.SimServer {
	t.Helper()
	return rrimock.NewSimServer(t, append([]rrimock.SimOption{rrimock.WithClockStart(t0)}, opts...)...)
}

func TestOracleCreateCheckInfoDelete(t *testing.T) {
	srv := newSim(t)
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	requireOK(t, createDomain(t, c, "example.de", h, okNS))
	assert.Equal(t, "connect", domainStatus(t, c, "example.de"))

	info := send(t, c, gorri.NewInfoDomainQuery("example.de"))
	requireOK(t, info)
	assert.Equal(t, okNS, info.Field("Nserver"))
	require.Len(t, info.Entities(), 1)
	assert.Equal(t, h.String(), info.Entities()[0].FirstField("Handle"))

	requireOK(t, send(t, c, gorri.NewDeleteDomainQuery("example.de")))
	assert.Equal(t, "redemptionPeriod", domainStatus(t, c, "example.de"))
}

func TestOracleCreateErrors(t *testing.T) {
	srv := newSim(t)
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	req := mkContact(t, c, accA, "R1", gorri.ContactTypeRequest)
	requireOK(t, createDomain(t, c, "example.de", h, okNS))

	requireFail(t, createDomain(t, c, "example.de", h, okNS), 63310062004)
	requireFail(t, createDomain(t, c, "onens.de", h, okNS[:1]), 53300102920)
	requireFail(t, createDomain(t, c, "twoholder.de", gorri.NewDenicHandle(accA, "NOPE"), okNS), 53000060009)
	requireFail(t, createDomain(t, c, "threereq.de", req, okNS), 63300080700)
}

func TestOracleFailedPredelegation(t *testing.T) {
	srv := newSim(t, rrimock.WithFailingNameservers("ns.bad.example"))
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	r := createDomain(t, c, "faildom.de", h, []string{"ns.bad.example", "ns2.example.net"})
	requireOK(t, r)
	assert.Contains(t, msgIDs(r), int64(33300102900))
	assert.Equal(t, "failed", domainStatus(t, c, "faildom.de"))

	advance(t, srv, "719h")
	assert.Equal(t, "failed", domainStatus(t, c, "faildom.de"))
	advance(t, srv, "1h")
	assert.Equal(t, "free", domainStatus(t, c, "faildom.de"))
}

func TestOracleUpdateRevivesFailed(t *testing.T) {
	srv := newSim(t, rrimock.WithFailingNameservers("ns.bad.example"))
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	bad := []string{"ns.bad.example", "ns2.example.net"}
	requireOK(t, createDomain(t, c, "faildom.de", h, bad))
	require.Equal(t, "failed", domainStatus(t, c, "faildom.de"))

	upd := func(ns []string) *gorri.Response {
		return send(t, c, gorri.NewUpdateDomainQuery("faildom.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{h}, NameServers: ns}))
	}
	r := upd(okNS)
	requireOK(t, r)
	assert.Contains(t, msgIDs(r), int64(53000080013))
	assert.Equal(t, "connect", domainStatus(t, c, "faildom.de"))
	advance(t, srv, "30d")
	assert.Equal(t, "connect", domainStatus(t, c, "faildom.de"), "deadline cleared")

	requireOK(t, upd(bad))
	assert.Equal(t, "failed", domainStatus(t, c, "faildom.de"))
	advance(t, srv, "29d")
	assert.Equal(t, "failed", domainStatus(t, c, "faildom.de"))
	advance(t, srv, "1d")
	assert.Equal(t, "free", domainStatus(t, c, "faildom.de"))
}

func TestOracleUpdateWholesale(t *testing.T) {
	srv := newSim(t)
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	gr := mkContact(t, c, accA, "R1", gorri.ContactTypeRequest)
	ab := mkContact(t, c, accA, "R2", gorri.ContactTypeRequest)
	requireOK(t, send(t, c, gorri.NewCreateDomainQuery("example.de", gorri.DomainData{
		HolderHandles: []gorri.DenicHandle{h}, GeneralRequestHandles: []gorri.DenicHandle{gr},
		AbuseContactHandles: []gorri.DenicHandle{ab}, NameServers: okNS})))
	info := send(t, c, gorri.NewInfoDomainQuery("example.de"))
	assert.Contains(t, info.String(), "[GENERAL REQUEST]")
	assert.Contains(t, info.String(), "[ABUSE CONTACT]")

	newNS := []string{"ns3.example.net", "ns4.example.net"}
	requireOK(t, send(t, c, gorri.NewUpdateDomainQuery("example.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{h}, NameServers: newNS})))
	info = send(t, c, gorri.NewInfoDomainQuery("example.de"))
	requireOK(t, info)
	assert.NotContains(t, info.String(), "[GENERAL REQUEST]")
	assert.NotContains(t, info.String(), "[ABUSE CONTACT]")
	assert.Equal(t, newNS, info.Field("Nserver"))
}

const chholderSeed = `
version: 1
now: 2026-01-01T00:00:00Z
contacts:
  - {handle: DENIC-1000042-P1, regacc: DENIC-1000042, type: PERSON, name: A, address: [S 1], postalcode: "12345", city: Berlin, countrycode: DE, email: [a@example.de]}
  - {handle: DENIC-1000042-P2, regacc: DENIC-1000042, type: PERSON, name: B, address: [S 2], postalcode: "12345", city: Berlin, countrycode: DE, email: [b@example.de]}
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

func TestOracleChHolder(t *testing.T) {
	srv := newSim(t, rrimock.WithSeedYAML([]byte(chholderSeed)))
	c := newClient(t, srv, accA)
	chk := send(t, c, gorri.NewCheckDomainQuery("example.de"))
	require.NotEmpty(t, chk.FirstField("AuthInfo2"))

	p2 := gorri.NewDenicHandle(accA, "P2")
	r := send(t, c, gorri.NewChangeHolderQuery("example.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{p2}, NameServers: okNS}))
	requireOK(t, r)
	assert.Contains(t, msgIDs(r), int64(16330088732))

	info := send(t, c, gorri.NewInfoDomainQuery("example.de"))
	require.Len(t, info.Entities(), 1)
	assert.Equal(t, p2.String(), info.Entities()[0].FirstField("Handle"))
	chk = send(t, c, gorri.NewCheckDomainQuery("example.de"))
	assert.Empty(t, chk.FirstField("AuthInfo2"))
}

func TestOracleRestore(t *testing.T) {
	srv := newSim(t)
	a := newClient(t, srv, accA)
	b := newClient(t, srv, accB)
	h := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
	requireOK(t, createDomain(t, a, "example.de", h, okNS))
	requireFail(t, send(t, a, gorri.NewRestoreDomainQuery("example.de")), 66310082014)

	requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
	requireFail(t, send(t, b, gorri.NewRestoreDomainQuery("example.de")), 63300022003)
	requireOK(t, send(t, a, gorri.NewRestoreDomainQuery("example.de")))
	assert.Equal(t, "connect", domainStatus(t, a, "example.de"))
}

func TestOracleRedemptionExpiry(t *testing.T) {
	run := func(t *testing.T, step func(srv *rrimock.SimServer)) []byte {
		srv := newSim(t)
		a := newClient(t, srv, accA)
		b := newClient(t, srv, accB)
		h := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
		requireOK(t, createDomain(t, a, "example.de", h, okNS))
		requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
		step(srv)
		assert.Equal(t, "free", domainStatus(t, b, "example.de"))
		hb := mkContact(t, b, accB, "P1", gorri.ContactTypePerson)
		requireOK(t, createDomain(t, b, "example.de", hb, okNS))
		st, err := srv.State()
		require.NoError(t, err)
		return st
	}
	var coarse, fine []byte
	t.Run("coarse", func(t *testing.T) {
		coarse = run(t, func(srv *rrimock.SimServer) { advance(t, srv, "720h") })
	})
	t.Run("fine", func(t *testing.T) {
		fine = run(t, func(srv *rrimock.SimServer) {
			for range 720 {
				advance(t, srv, "1h")
			}
		})
	})
	assert.Equal(t, string(coarse), string(fine), "step size must not change the final state")

	t.Run("boundary", func(t *testing.T) {
		srv := newSim(t)
		a := newClient(t, srv, accA)
		h := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
		requireOK(t, createDomain(t, a, "example.de", h, okNS))
		requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
		advance(t, srv, "719h59m")
		assert.Equal(t, "redemptionPeriod", domainStatus(t, a, "example.de"))
		advance(t, srv, "60s")
		assert.Equal(t, "free", domainStatus(t, a, "example.de"))
	})
}

func TestOraclePresetDenicTest(t *testing.T) {
	t.Run("redemption", func(t *testing.T) {
		srv := newSim(t, rrimock.WithPreset("denic-test"))
		a := newClient(t, srv, accA)
		h := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
		requireOK(t, createDomain(t, a, "example.de", h, okNS))
		requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
		advance(t, srv, "23h")
		assert.Equal(t, "redemptionPeriod", domainStatus(t, a, "example.de"))
		advance(t, srv, "1h")
		assert.Equal(t, "free", domainStatus(t, a, "example.de"))
	})
	t.Run("failed", func(t *testing.T) {
		srv := newSim(t, rrimock.WithPreset("denic-test"), rrimock.WithFailingNameservers("ns.bad.example"))
		a := newClient(t, srv, accA)
		h := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
		requireOK(t, createDomain(t, a, "faildom.de", h, []string{"ns.bad.example", "ns2.example.net"}))
		advance(t, srv, "23h")
		assert.Equal(t, "failed", domainStatus(t, a, "faildom.de"))
		advance(t, srv, "1h")
		assert.Equal(t, "free", domainStatus(t, a, "faildom.de"))
	})
	t.Run("explicit override", func(t *testing.T) {
		srv := newSim(t, rrimock.WithPreset("denic-test"), rrimock.WithRedemption(48*time.Hour))
		a := newClient(t, srv, accA)
		h := mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
		requireOK(t, createDomain(t, a, "example.de", h, okNS))
		requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
		advance(t, srv, "47h")
		assert.Equal(t, "redemptionPeriod", domainStatus(t, a, "example.de"))
		advance(t, srv, "1h")
		assert.Equal(t, "free", domainStatus(t, a, "example.de"))
	})
}
