//go:build unit

package rri_test

import (
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

const queueSeed = `
version: 1
now: 2026-01-01T00:00:00Z
queues:
  DENIC-1000042:
    - {id: m1, type: domaindelete, time: 2025-12-30T00:00:00Z, domain: a.de, ace: a.de}
    - {id: m2, type: expire, time: 2025-12-31T00:00:00Z, domain: b.de, ace: b.de}
    - {id: m3, type: expire, time: 2025-12-31T12:00:00Z, domain: c.de, ace: c.de}
  DENIC-1000043:
    - {id: o1, type: expire, time: 2025-12-29T00:00:00Z, domain: z.de, ace: z.de}
`

func TestOracleQueueEmpty(t *testing.T) {
	srv := newSim(t)
	c := newClient(t, srv, accA)
	r := send(t, c, gorri.NewQueueReadQuery(""))
	requireOK(t, r)
	assert.Equal(t, "0", r.FirstField("Msgcnt"))
}

func TestOracleQueueOldestOnly(t *testing.T) {
	srv := newSim(t, rrimock.WithSeedYAML([]byte(queueSeed)))
	a := newClient(t, srv, accA)
	b := newClient(t, srv, accB)

	r := send(t, a, gorri.NewQueueReadQuery(""))
	requireOK(t, r)
	assert.Equal(t, "3", r.FirstField("Msgcnt"))
	assert.Equal(t, "m1", r.FirstField("Msgid"))
	assert.Equal(t, "domaindelete", r.FirstField("Msgtype"))

	// Filter by type: the oldest expire message.
	r = send(t, a, gorri.NewQueueReadQuery("expire"))
	requireOK(t, r)
	assert.Equal(t, "2", r.FirstField("Msgcnt"))
	assert.Equal(t, "m2", r.FirstField("Msgid"))

	// Only the oldest can be deleted.
	requireFail(t, send(t, a, gorri.NewQueueDeleteQuery("m2", "")), 63650063607)
	requireFail(t, send(t, a, gorri.NewQueueDeleteQuery("nope", "")), 63650063609)
	requireOK(t, send(t, a, gorri.NewQueueDeleteQuery("m1", "")))
	r = send(t, a, gorri.NewQueueReadQuery(""))
	assert.Equal(t, "m2", r.FirstField("Msgid"))
	assert.Equal(t, "2", r.FirstField("Msgcnt"))

	// Per-RegAcc isolation.
	r = send(t, b, gorri.NewQueueReadQuery(""))
	assert.Equal(t, "o1", r.FirstField("Msgid"))
	requireFail(t, send(t, b, gorri.NewQueueDeleteQuery("m2", "")), 63650063609)

	// Unknown message type.
	requireFail(t, send(t, a, gorri.NewQueueReadQuery("bogus")), 63600063502)
}

func TestOracleAuthInfo2NotifyQueued(t *testing.T) {
	e := newAuthEnv(t)
	_ = e.authInfo2(t, e.a)
	r := send(t, e.a, gorri.NewQueueReadQuery(""))
	requireOK(t, r)
	require.Equal(t, "authinfo2notify", r.FirstField("Msgtype"))
	assert.Equal(t, e.domain, r.FirstField("Domain"))
	requireOK(t, send(t, e.a, gorri.NewQueueDeleteQuery(r.FirstField("Msgid"), "")))
	assert.Equal(t, "0", send(t, e.a, gorri.NewQueueReadQuery("")).FirstField("Msgcnt"))
}
