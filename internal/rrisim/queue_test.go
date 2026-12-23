//go:build unit

package rrisim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

func queueReg(t *testing.T) *Registry {
	t.Helper()
	r := newReg(t, Policy{})
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	m := func(id, typ string, h int) seed.QueueMsg {
		return seed.QueueMsg{ID: id, Type: typ, Time: t0.Add(time.Duration(h) * time.Hour), Domain: "a.de", ACE: "a.de",
			Fields: []seed.QueueField{{K: "Extra", V: id}}}
	}
	require.NoError(t, r.LoadSeed(&seed.Seed{Version: 1, Queues: map[string][]seed.QueueMsg{
		acc:     {m("m3", "expire", -1), m("m1", "domaindelete", -3), m("m2", "expire", -2)},
		"other": {m("o1", "expire", -5)},
	}}))
	return r
}

func qreq(pairs ...string) Request {
	return Request{Fields: kv(pairs...), RegAcc: acc}
}

func fieldVal(resp Response, k string) (string, bool) {
	for _, f := range resp.Fields {
		if f.Key == k {
			return f.Value, true
		}
	}
	return "", false
}

func TestQueueReadEmpty(t *testing.T) {
	r := newReg(t, Policy{})
	resp := r.QueueRead(qreq("msgtype", ""))
	assert.Equal(t, "success", resp.Result)
	assert.Equal(t, []KV{{"Msgcnt", "0"}}, resp.Fields)
}

func TestQueueReadOldestAndCount(t *testing.T) {
	r := queueReg(t)
	for i := 0; i < 2; i++ { // READ does not remove
		resp := r.QueueRead(qreq())
		require.Equal(t, "success", resp.Result)
		v, _ := fieldVal(resp, "Msgcnt")
		assert.Equal(t, "3", v)
		v, _ = fieldVal(resp, "Msgid")
		assert.Equal(t, "m1", v)
		v, _ = fieldVal(resp, "Msgtype")
		assert.Equal(t, "domaindelete", v)
		v, _ = fieldVal(resp, "Extra")
		assert.Equal(t, "m1", v)
		assert.Equal(t, "Msgcnt", resp.Fields[0].Key)
		assert.Equal(t, "Msgtime", resp.Fields[1].Key)
	}
}

func TestQueueReadTypeFilter(t *testing.T) {
	r := queueReg(t)
	resp := r.QueueRead(qreq("msgtype", "EXPIRE"))
	require.Equal(t, "success", resp.Result)
	v, _ := fieldVal(resp, "Msgid")
	assert.Equal(t, "m2", v)
	v, _ = fieldVal(resp, "Msgcnt")
	assert.Equal(t, "2", v)
	bad := r.QueueRead(qreq("msgtype", "bogus"))
	assert.Equal(t, "failed", bad.Result)
	assert.Equal(t, CodeQueueTypeBad.ID, bad.Messages[0].Code.ID)
}

func TestQueueDeleteOnlyOldest(t *testing.T) {
	r := queueReg(t)
	resp := r.QueueDelete(qreq("msgid", "m1"))
	assert.Equal(t, "success", resp.Result)
	v, _ := fieldVal(r.QueueRead(qreq()), "Msgid")
	assert.Equal(t, "m2", v)
	assert.Equal(t, "success", r.QueueDelete(qreq("msgid", "m2", "msgtype", "expire")).Result)
	assert.Equal(t, "success", r.QueueDelete(qreq("msgid", "m3")).Result)
	v, _ = fieldVal(r.QueueRead(qreq()), "Msgcnt")
	assert.Equal(t, "0", v)
}

func TestQueueDeleteErrors(t *testing.T) {
	r := queueReg(t)
	code := func(resp Response) string {
		require.Equal(t, "failed", resp.Result)
		return resp.Messages[0].Code.ID
	}
	assert.Equal(t, "63650063607", code(r.QueueDelete(qreq("msgid", "m2"))))
	assert.Equal(t, "63650063607", code(r.QueueDelete(qreq("msgid", "m3", "msgtype", "expire"))))
	assert.Equal(t, "63650063609", code(r.QueueDelete(qreq("msgid", "nope"))))
	assert.Equal(t, "63650043610", code(r.QueueDelete(qreq())))
	assert.Equal(t, "63600063502", code(r.QueueDelete(qreq("msgid", "m1", "msgtype", "zzz"))))
	empty := newReg(t, Policy{})
	assert.Equal(t, "63650063609", code(empty.QueueDelete(qreq("msgid", "m1"))))
}

func TestQueuePerRegAcc(t *testing.T) {
	r := queueReg(t)
	o := Request{Fields: kv(), RegAcc: "other"}
	v, _ := fieldVal(r.QueueRead(o), "Msgid")
	assert.Equal(t, "o1", v)
	assert.Equal(t, "failed", r.QueueDelete(Request{Fields: kv("msgid", "m1"), RegAcc: "other"}).Result)
	assert.Equal(t, "success", r.QueueDelete(Request{Fields: kv("msgid", "o1"), RegAcc: "other"}).Result)
	v, _ = fieldVal(r.QueueRead(qreq()), "Msgcnt")
	assert.Equal(t, "3", v)
}

func TestQueueTieBreakBySeq(t *testing.T) {
	r := newReg(t, Policy{})
	now := r.Now()
	r.mu.Lock()
	a := r.enqueueLocked(acc, "expire", now, "a.de", "a.de")
	b := r.enqueueLocked(acc, "expire", now, "b.de", "b.de")
	r.mu.Unlock()
	assert.Less(t, a.Seq, b.Seq)
	assert.Len(t, a.ID, 36)
	v, _ := fieldVal(r.QueueRead(qreq()), "Msgid")
	assert.Equal(t, a.ID, v)
}

func TestQueueViaDispatch(t *testing.T) {
	r := queueReg(t)
	s := login(t, r)
	resp := r.Handle(s, kv("action", "QUEUE-READ"), HandleOptions{})
	assert.Equal(t, "success", resp.Result)
	assert.Equal(t, "success", r.Handle(s, kv("action", "QUEUE-DELETE", "msgid", "m1"), HandleOptions{}).Result)
	assert.Equal(t, CodeMockUnsupportedAction.ID, r.Handle(s, kv("action", "UPDATE", "object", "contact", "handle", "h"), HandleOptions{}).Messages[0].Code.ID)
}
