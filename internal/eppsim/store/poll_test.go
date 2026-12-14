//go:build unit

package store

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnqueueAssignsIDs(t *testing.T) {
	r := newReg(t, Options{})
	m, err := r.Enqueue("reg-a", Message{ID: 77, QDate: r.clock.Now().AddDate(1, 0, 0), Text: "one"})
	require.NoError(t, err)
	assert.Equal(t, 1, m.ID)
	assert.True(t, m.QDate.Equal(r.clock.Now()))
	m2, err := r.Enqueue("reg-b", Message{Text: "two"})
	require.NoError(t, err)
	assert.Equal(t, 2, m2.ID)
	e := kindOf(t, func() error { _, err := r.Enqueue("", Message{}); return err }())
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "clID", e.Value)
}

func TestEnqueueLimit(t *testing.T) {
	r := newReg(t, Options{MaxQueue: 2})
	for range 2 {
		_, err := r.Enqueue("reg-a", Message{Text: "x"})
		require.NoError(t, err)
	}
	_, err := r.Enqueue("reg-a", Message{Text: "y"})
	e := kindOf(t, err)
	assert.Equal(t, KindLimit, e.Kind)
	assert.Equal(t, "2", e.Value)
	n, _ := r.QueueHead("reg-a")
	assert.Equal(t, 2, n)
	m, err := r.Enqueue("reg-b", Message{})
	require.NoError(t, err)
	assert.Equal(t, 3, m.ID)
}

func TestEnqueueUnlimited(t *testing.T) {
	r := newReg(t, Options{})
	for range 500 {
		_, err := r.Enqueue("reg-a", Message{})
		require.NoError(t, err)
	}
	n, _ := r.QueueHead("reg-a")
	assert.Equal(t, 500, n)
}

func TestEnqueueCopies(t *testing.T) {
	r := newReg(t, Options{})
	m, err := r.Enqueue("reg-a", Message{Transfer: &TransferView{Name: "a.example", Status: "pending"}})
	require.NoError(t, err)
	m.Transfer.Status = "mutated"
	h, _, _ := r.PollReq("reg-a")
	assert.Equal(t, "pending", h.Transfer.Status)
	h.Transfer.Status = "mutated"
	h2, _, _ := r.PollReq("reg-a")
	assert.Equal(t, "pending", h2.Transfer.Status)
}

func fill(t *testing.T, r *Registry, clID string, n int) {
	t.Helper()
	for i := range n {
		_, err := r.Enqueue(clID, Message{Text: "m" + strconv.Itoa(i+1)})
		require.NoError(t, err)
	}
}

func TestPollQueueFIFO(t *testing.T) {
	r := newReg(t, Options{})
	_, _, ok := r.PollReq("reg-a")
	assert.False(t, ok)
	fill(t, r, "reg-a", 3)
	for range 2 {
		m, n, ok := r.PollReq("reg-a")
		require.True(t, ok)
		assert.Equal(t, 3, n)
		assert.Equal(t, "m1", m.Text)
	}
}

func TestPollAckHeadOnly(t *testing.T) {
	r := newReg(t, Options{})
	fill(t, r, "reg-a", 3)
	_, err := r.PollAck("reg-a", "2")
	e := kindOf(t, err)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "2", e.Value)
	assert.Contains(t, e.Reason, "msgID 1")
	for _, bad := range []string{"99", "01"} {
		_, err = r.PollAck("reg-a", bad)
		e = kindOf(t, err)
		assert.Equal(t, KindNotFound, e.Kind)
		assert.Equal(t, bad, e.Value)
	}
	n, _ := r.QueueHead("reg-a")
	assert.Equal(t, 3, n)
	rem, err := r.PollAck("reg-a", "1")
	require.NoError(t, err)
	assert.Equal(t, 2, rem)
	m, n, _ := r.PollReq("reg-a")
	assert.Equal(t, "m2", m.Text)
	assert.Equal(t, 2, n)
	for _, id := range []string{"2", "3"} {
		_, err = r.PollAck("reg-a", id)
		require.NoError(t, err)
	}
	_, _, ok := r.PollReq("reg-a")
	assert.False(t, ok)
	_, present := r.queues["reg-a"]
	assert.False(t, present)
}

func TestPollAckEmpty(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.PollAck("reg-a", "1")
	e := kindOf(t, err)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "no message with this msgID (queue is empty)", e.Reason)
}

func TestQueueHead(t *testing.T) {
	r := newReg(t, Options{})
	n, id := r.QueueHead("reg-a")
	assert.Equal(t, 0, n)
	assert.Equal(t, "", id)
	fill(t, r, "reg-a", 2)
	_, err := r.PollAck("reg-a", "1")
	require.NoError(t, err)
	n, id = r.QueueHead("reg-a")
	assert.Equal(t, 1, n)
	assert.Equal(t, "2", id)
}

func TestPollQueuesPerRegistrar(t *testing.T) {
	r := newReg(t, Options{})
	fill(t, r, "reg-a", 1)
	fill(t, r, "reg-b", 1)
	_, err := r.PollAck("reg-a", "1")
	require.NoError(t, err)
	n, id := r.QueueHead("reg-b")
	assert.Equal(t, 1, n)
	assert.Equal(t, "2", id)
}
