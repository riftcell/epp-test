//go:build unit

package rri_test

import (
	"context"
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
	"github.com/riftcell/epp-test/pkg/registrar"
)

// queueSeedSample is the seed snippet shown in the docs.
const queueSeedSample = `version: 1
now: 2026-01-01T00:00:00Z
queues:
  DENIC-1000042:
    - {id: m1, type: domaindelete, time: 2025-12-30T00:00:00Z, domain: a.de, ace: a.de}
    - {id: m2, type: expire, time: 2025-12-31T00:00:00Z, domain: b.de, ace: b.de}
    - {id: m3, type: expire, time: 2025-12-31T12:00:00Z, domain: c.de, ace: c.de}`

// TestSampleTransit: TRANSIT moves the domain into DENIC administration; it does not transfer it
// (docs/how-to-denic-rri.md#transit). The gainer then takes it over with AuthInfo2 and CHPROV.
func TestSampleTransit(t *testing.T) {
	sim := startSim(t, "denic-test")
	_ = ownerWithDomain(t, sim)
	oc := rawClient(t, sim, owner)
	requireOK(t, send(t, oc, gorri.NewTransitDomainQuery(domain, true)))

	b := adapterFor(t, sim, gainer, sim.AdminURL())
	mkHolder(t, b, gainer)
	res, err := b.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: domain, Op: "authinfo2"})
	require.NoError(t, err)
	require.NotEmpty(t, res.AuthInfo)

	_, err = b.TransferDomain(context.Background(), chprovReq(res.AuthInfo))
	require.NoError(t, err)
	requireRegAcc(t, sim, gainer)
}

func TestSampleQueue(t *testing.T) {
	sim := startSimWith(t, rrimock.WithSeedYAML([]byte(queueSeedSample)))
	c := rawClient(t, sim, "DENIC-1000042")

	r := send(t, c, gorri.NewQueueReadQuery(""))
	requireOK(t, r)
	assert.Equal(t, "3", r.FirstField("Msgcnt"))
	assert.Equal(t, "m1", r.FirstField("Msgid"))
	assert.Equal(t, "domaindelete", r.FirstField("Msgtype"))

	r = send(t, c, gorri.NewQueueReadQuery("expire"))
	requireOK(t, r)
	assert.Equal(t, "2", r.FirstField("Msgcnt"))
	assert.Equal(t, "m2", r.FirstField("Msgid"))

	// Only the oldest message can be deleted.
	requireFail(t, send(t, c, gorri.NewQueueDeleteQuery("m2", "")), 63650063607)
	requireFail(t, send(t, c, gorri.NewQueueDeleteQuery("nope", "")), 63650063609)
	requireOK(t, send(t, c, gorri.NewQueueDeleteQuery("m1", "")))
	r = send(t, c, gorri.NewQueueReadQuery(""))
	assert.Equal(t, "m2", r.FirstField("Msgid"))

	requireFail(t, send(t, c, gorri.NewQueueReadQuery("bogus")), 63600063502)
}
