//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ctFixture: reg-a sponsors contact regc1 (authInfo pw-regc1) which is the registrant of example.com.
func ctFixture(t *testing.T, o Options) *Registry {
	t.Helper()
	o.ContactTransfer = true
	r := xferFixture(t, o)
	return r
}

func ctKind(t *testing.T, err error) Kind {
	t.Helper()
	require.Error(t, err)
	return storeErr(t, err).Kind
}

func TestContactTransferRequest(t *testing.T) {
	r := ctFixture(t, Options{})
	now := r.clock.Now()
	v, err := r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	assert.Equal(t, TrPending, v.Status)
	assert.True(t, v.Contact)
	assert.Equal(t, "regc1", v.Name)
	assert.Equal(t, now, v.ReDate)
	c, _, err := r.InfoContact("reg-a", "regc1", nil)
	require.NoError(t, err)
	assert.Contains(t, c.Statuses, "pendingTransfer")
	require.NoError(t, r.CheckInvariants())
	for _, cl := range []string{"reg-a", "reg-b"} {
		m, _, ok := r.PollReq(cl)
		require.True(t, ok, cl)
		assert.Equal(t, MsgTransferRequested, m.Text)
		assert.True(t, m.Transfer.Contact)
		assert.Equal(t, now, m.QDate)
	}

	_, err = r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	assert.Equal(t, KindPendingTransfer, ctKind(t, err))
}

func TestContactTransferRequestErrors(t *testing.T) {
	r := ctFixture(t, Options{})
	_, err := r.ContactTransferRequest("reg-b", "nonexist", "x")
	assert.Equal(t, KindNotFound, ctKind(t, err))
	_, err = r.ContactTransferRequest("reg-a", "regc1", "pw-regc1")
	assert.Equal(t, KindNotEligible, ctKind(t, err))
	_, err = r.ContactTransferRequest("reg-b", "regc1", "")
	assert.Equal(t, KindMissing, ctKind(t, err))
	_, err = r.ContactTransferRequest("reg-b", "regc1", "wrong")
	assert.Equal(t, KindAuthInfo, ctKind(t, err))

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "regc1", AddStatus: []string{"clientTransferProhibited"}})
	require.NoError(t, err)
	_, err = r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	assert.Equal(t, KindProhibited, ctKind(t, err))
}

func TestContactTransferApprove(t *testing.T) {
	r := ctFixture(t, Options{})
	before, _, err := r.InfoContact("reg-a", "regc1", nil)
	require.NoError(t, err)
	dom0 := infoClID(t, r, "example.com")
	_, err = r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	r.clock.Advance(time.Hour)
	now := r.clock.Now()

	_, err = r.ContactTransferApprove("reg-b", "regc1")
	assert.Equal(t, KindNotSponsor, ctKind(t, err))
	v, err := r.ContactTransferApprove("reg-a", "regc1")
	require.NoError(t, err)
	assert.Equal(t, TrClientApproved, v.Status)
	assert.Equal(t, now, v.AcDate)

	c, _, err := r.InfoContact("reg-b", "regc1", nil)
	require.NoError(t, err)
	assert.Equal(t, "reg-b", c.ClID)
	assert.Equal(t, now, c.TrDate)
	assert.NotEqual(t, before.AuthInfo, c.AuthInfo)
	assert.NotContains(t, c.Statuses, "pendingTransfer")
	assert.Equal(t, before.UpDate, c.UpDate)
	assert.Equal(t, dom0.ClID, infoClID(t, r, "example.com").ClID)
	require.NoError(t, r.CheckInvariants())

	_, err = r.ContactTransferApprove("reg-a", "regc1")
	assert.Equal(t, KindNotPending, ctKind(t, err))
	// Query works after completion, for either party; a third party is refused.
	q, err := r.ContactTransferQuery("reg-a", "regc1")
	require.NoError(t, err)
	assert.Equal(t, TrClientApproved, q.Status)
	_, err = r.ContactTransferQuery("reg-c", "regc1")
	assert.Equal(t, KindNotSponsor, ctKind(t, err))
	for _, cl := range []string{"reg-a", "reg-b"} {
		assert.Equal(t, []string{MsgTransferRequested, MsgTransferApproved}, texts(r, cl))
	}
}

func TestContactTransferRejectCancel(t *testing.T) {
	r := ctFixture(t, Options{})
	_, err := r.ContactTransferReject("reg-a", "regc1")
	assert.Equal(t, KindNotPending, ctKind(t, err))

	_, err = r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	_, err = r.ContactTransferReject("reg-b", "regc1")
	assert.Equal(t, KindNotSponsor, ctKind(t, err))
	v, err := r.ContactTransferReject("reg-a", "regc1")
	require.NoError(t, err)
	assert.Equal(t, TrClientRejected, v.Status)
	c, _, _ := r.InfoContact("reg-a", "regc1", nil)
	assert.Equal(t, "reg-a", c.ClID)
	assert.True(t, c.TrDate.IsZero())
	assert.NotContains(t, c.Statuses, "pendingTransfer")

	_, err = r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	_, err = r.ContactTransferCancel("reg-a", "regc1")
	assert.Equal(t, KindNotSponsor, ctKind(t, err))
	v, err = r.ContactTransferCancel("reg-b", "regc1")
	require.NoError(t, err)
	assert.Equal(t, TrClientCancelled, v.Status)
	require.NoError(t, r.CheckInvariants())
}

func TestContactTransferAutoApprove(t *testing.T) {
	r := ctFixture(t, Options{TransferWindow: autoWin})
	v, err := r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	T := v.ReDate
	r.clock.Advance(14 * time.Second)
	c, _, _ := r.InfoContact("reg-a", "regc1", nil)
	assert.Equal(t, "reg-a", c.ClID)
	r.clock.Advance(10 * time.Hour)
	c, _, _ = r.InfoContact("reg-b", "regc1", nil)
	assert.Equal(t, "reg-b", c.ClID)
	assert.Equal(t, T.Add(autoWin), c.TrDate)
	q, err := r.ContactTransferQuery("reg-a", "regc1")
	require.NoError(t, err)
	assert.Equal(t, TrServerApproved, q.Status)
	assert.Equal(t, T.Add(autoWin), q.AcDate)
	for _, cl := range []string{"reg-a", "reg-b"} {
		var found bool
		for {
			m, _, ok := r.PollReq(cl)
			if !ok {
				break
			}
			if m.Text == MsgTransferAutoApproved {
				found = true
				assert.Equal(t, T.Add(autoWin), m.QDate)
			}
			_, err := r.PollAck(cl, m.MsgID())
			require.NoError(t, err)
		}
		assert.True(t, found, cl)
	}
	require.NoError(t, r.CheckInvariants())
}

func TestContactAndDomainTransferOrder(t *testing.T) {
	r := ctFixture(t, Options{TransferWindow: autoWin})
	_, err := r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	_, err = xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.clock.Advance(time.Minute)
	r.Settle()
	// Same deadline: the domain (rank 1) completes before the contact (rank 2), so its message IDs are lower.
	var ids []string
	for {
		m, _, ok := r.PollReq("reg-b")
		if !ok {
			break
		}
		if m.Text == MsgTransferAutoApproved {
			ids = append(ids, m.Transfer.Name)
		}
		_, err := r.PollAck("reg-b", m.MsgID())
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"example.com", "regc1"}, ids)
}

func TestContactTransferDisabled(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	assert.Equal(t, KindUnimplemented, ctKind(t, err))
	_, err = r.ContactTransferApprove("reg-a", "regc1")
	assert.Equal(t, KindUnimplemented, ctKind(t, err))
	_, err = r.ContactTransferReject("reg-a", "regc1")
	assert.Equal(t, KindUnimplemented, ctKind(t, err))
	_, err = r.ContactTransferCancel("reg-b", "regc1")
	assert.Equal(t, KindUnimplemented, ctKind(t, err))
	_, err = r.ContactTransferQuery("reg-a", "regc1")
	assert.Equal(t, KindUnimplemented, ctKind(t, err))
}

func TestContactTransferInvariantDetects(t *testing.T) {
	r := ctFixture(t, Options{})
	_, err := r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
	require.NoError(t, err)
	r.contacts["regc1"].Statuses = nil
	assert.Error(t, r.CheckInvariants())
}
