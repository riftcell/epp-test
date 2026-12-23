//go:build unit

package rri_test

import (
	"sort"
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

// surfaceCase is one row of the full go-rriclient command surface. action is the QueryAction value ("CHPROV"),
// wantOK says whether the stateful server must answer success.
type surfaceCase struct {
	action string
	name   string
	wantOK bool
	run    func(t *testing.T)
}

const surfaceQueueSeed = `
version: 1
now: 2026-01-01T00:00:00Z
queues:
  DENIC-1000042:
    - {id: m1, type: expire, time: 2025-12-30T00:00:00Z, domain: a.de, ace: a.de}
`

// surfaceCases lists, for every go-rriclient action, one success and one failure case.
func surfaceCases() []surfaceCase {
	own := func(t *testing.T) (*rrimock.SimServer, *gorri.Client, *gorri.Client, gorri.DenicHandle) {
		srv := newSim(t)
		a, b := newClient(t, srv, accA), newClient(t, srv, accB)
		return srv, a, b, mkContact(t, a, accA, "P1", gorri.ContactTypePerson)
	}
	withDomain := func(t *testing.T) (*rrimock.SimServer, *gorri.Client, *gorri.Client, gorri.DenicHandle) {
		srv, a, b, h := own(t)
		requireOK(t, createDomain(t, a, "example.de", h, okNS))
		return srv, a, b, h
	}
	return []surfaceCase{
		{"LOGIN", "success", true, func(t *testing.T) {
			srv := newSim(t, rrimock.WithUsers(map[string]string{regAccName(accA): "pw"}))
			_ = newClient(t, srv, accA)
		}},
		{"LOGIN", "failure", false, func(t *testing.T) {
			srv := newSim(t, rrimock.WithUsers(map[string]string{regAccName(accA): "pw"}))
			requireFail(t, parse(t, dialRaw(t, srv).login(regAccName(accA), md5hex("wrong"))), 83000000010)
		}},
		{"LOGOUT", "success", true, func(t *testing.T) {
			srv := newSim(t)
			c := newClient(t, srv, accA)
			require.NoError(t, c.Logout())
			assert.False(t, c.IsLoggedIn())
		}},
		{"LOGOUT", "failure", false, func(t *testing.T) {
			// After LOGOUT the session is gone: the server closes the connection, so the next command fails.
			srv := newSim(t)
			raw := dialRaw(t, srv)
			requireOK(t, parse(t, raw.login(regAccName(accA), md5hex("pw"))))
			requireOK(t, parse(t, raw.do("action: LOGOUT\n")))
			// The write may still succeed locally; the read must fail either way.
			_ = rrimock.WriteRRIFrame(raw.c, []byte("action: CHECK\ndomain: example.de\n"))
			_, err := rrimock.ReadRRIFrame(raw.c)
			require.Error(t, err)
		}},
		{"CHECK", "success", true, func(t *testing.T) {
			_, a, _, _ := own(t)
			assert.Equal(t, "free", domainStatus(t, a, "example.de"))
		}},
		{"CHECK", "failure", false, func(t *testing.T) {
			_, a, _, _ := own(t)
			r := send(t, a, gorri.NewQuery(gorri.LatestVersion, gorri.ActionCheck, gorri.NewQueryFieldList(), nil))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"INFO", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewInfoDomainQuery("example.de")))
		}},
		{"INFO", "failure", false, func(t *testing.T) {
			_, a, _, _ := own(t)
			r := send(t, a, gorri.NewInfoDomainQuery("missing.de"))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"CREATE", "success", true, func(t *testing.T) {
			_, a, _, h := own(t)
			requireOK(t, createDomain(t, a, "example.de", h, okNS))
		}},
		{"CREATE", "failure", false, func(t *testing.T) {
			_, a, _, h := withDomain(t)
			requireFail(t, createDomain(t, a, "example.de", h, okNS), 63310062004)
		}},
		{"UPDATE", "success", true, func(t *testing.T) {
			_, a, _, h := withDomain(t)
			ns := []string{"ns3.example.net", "ns4.example.net"}
			requireOK(t, send(t, a, gorri.NewUpdateDomainQuery("example.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{h}, NameServers: ns})))
		}},
		{"UPDATE", "failure", false, func(t *testing.T) {
			_, _, b, h := withDomain(t)
			r := send(t, b, gorri.NewUpdateDomainQuery("example.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{h}, NameServers: okNS}))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"CHHOLDER", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			p2 := mkContact(t, a, accA, "P2", gorri.ContactTypePerson)
			requireOK(t, send(t, a, gorri.NewChangeHolderQuery("example.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{p2}, NameServers: okNS})))
		}},
		{"CHHOLDER", "failure", false, func(t *testing.T) {
			_, _, b, h := withDomain(t)
			r := send(t, b, gorri.NewChangeHolderQuery("example.de", gorri.DomainData{HolderHandles: []gorri.DenicHandle{h}, NameServers: okNS}))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"DELETE", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
		}},
		{"DELETE", "failure", false, func(t *testing.T) {
			_, a, _, _ := own(t)
			r := send(t, a, gorri.NewDeleteDomainQuery("missing.de"))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"RESTORE", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewDeleteDomainQuery("example.de")))
			requireOK(t, send(t, a, gorri.NewRestoreDomainQuery("example.de")))
		}},
		{"RESTORE", "failure", false, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireFail(t, send(t, a, gorri.NewRestoreDomainQuery("example.de")), 66310082014)
		}},
		{"TRANSIT", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewTransitDomainQuery("example.de", false)))
		}},
		{"TRANSIT", "failure", false, func(t *testing.T) {
			_, _, b, _ := withDomain(t)
			r := send(t, b, gorri.NewTransitDomainQuery("example.de", false))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"CREATE-AUTHINFO1", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewCreateAuthInfo1Query("example.de", "plain", t0.AddDate(0, 0, 7))))
		}},
		{"CREATE-AUTHINFO1", "failure", false, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			r := send(t, a, gorri.NewCreateAuthInfo1Query("example.de", "plain", t0.AddDate(0, 0, 90)))
			assert.False(t, r.IsSuccessful(), r.String())
		}},
		{"CREATE-AUTHINFO2", "success", true, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewCreateAuthInfo2Query("example.de")))
		}},
		{"CREATE-AUTHINFO2", "failure", false, func(t *testing.T) {
			_, a, _, _ := withDomain(t)
			requireOK(t, send(t, a, gorri.NewCreateAuthInfo2Query("example.de")))
			requireFail(t, send(t, a, gorri.NewCreateAuthInfo2Query("example.de")), 63393068704)
		}},
		{"CHPROV", "success", true, func(t *testing.T) {
			_, a, b, _ := withDomain(t)
			hb := mkContact(t, b, accB, "P1", gorri.ContactTypePerson)
			requireOK(t, send(t, a, gorri.NewCreateAuthInfo1Query("example.de", "plain", t0.AddDate(0, 0, 7))))
			requireOK(t, send(t, b, gorri.NewChangeProviderQuery("example.de", "plain", gorri.DomainData{HolderHandles: []gorri.DenicHandle{hb}, NameServers: okNS})))
		}},
		{"CHPROV", "failure", false, func(t *testing.T) {
			_, _, b, _ := withDomain(t)
			hb := mkContact(t, b, accB, "P1", gorri.ContactTypePerson)
			requireFail(t, send(t, b, gorri.NewChangeProviderQuery("example.de", "wrong", gorri.DomainData{HolderHandles: []gorri.DenicHandle{hb}, NameServers: okNS})), 63370088701)
		}},
		{"QUEUE-READ", "success", true, func(t *testing.T) {
			srv := newSim(t)
			requireOK(t, send(t, newClient(t, srv, accA), gorri.NewQueueReadQuery("")))
		}},
		{"QUEUE-READ", "failure", false, func(t *testing.T) {
			srv := newSim(t)
			requireFail(t, send(t, newClient(t, srv, accA), gorri.NewQueueReadQuery("bogus")), 63600063502)
		}},
		{"QUEUE-DELETE", "success", true, func(t *testing.T) {
			srv := newSim(t, rrimock.WithSeedYAML([]byte(surfaceQueueSeed)))
			requireOK(t, send(t, newClient(t, srv, accA), gorri.NewQueueDeleteQuery("m1", "")))
		}},
		{"QUEUE-DELETE", "failure", false, func(t *testing.T) {
			srv := newSim(t)
			requireFail(t, send(t, newClient(t, srv, accA), gorri.NewQueueDeleteQuery("nope", "")), 63650063609)
		}},
	}
}

// runSurface runs every surface case as a subtest of t and returns the set of covered "ACTION:ok" and
// "ACTION:fail" marks of the subtests that passed. The guard calls it directly, so it never depends on test order.
func runSurface(t *testing.T) map[string]bool {
	t.Helper()
	covered := map[string]bool{}
	for _, c := range surfaceCases() {
		if t.Run(c.action+"/"+c.name, c.run) {
			mark := c.action + ":fail"
			if c.wantOK {
				mark = c.action + ":ok"
			}
			covered[mark] = true
		}
	}
	return covered
}

func TestOracleFullSurface(t *testing.T) {
	covered := runSurface(t)
	var keys []string
	for k := range covered {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	assert.GreaterOrEqual(t, len(keys), 30, "every action needs a success and a failure case: %v", keys)
}
