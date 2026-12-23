//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gateReq(r *Registry, clID string) (TransferView, error) {
	pw := "pw-ex"
	return r.TransferRequest(clID, DomainTransferReq{Name: "example.com", AuthInfo: &pw, TRID: TRID{Cl: "cl-9", Sv: "sv-9"}})
}

func TestPendingTransferGateRequest(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingTransfer, TransferWindow: 10 * time.Minute})
	v, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	assert.Equal(t, TrPending, v.Status)
	assert.Equal(t, r.clock.Now(), v.ReDate)
	d := r.domains["example.com"]
	assert.Contains(t, d.Statuses, "pendingTransfer")
	assert.Nil(t, d.Transfer)
	acts := r.PendingActions()
	require.Len(t, acts, 1)
	assert.Equal(t, PendingKindTransfer, acts[0].Kind)
	assert.Equal(t, "reg-b", acts[0].Requester)
	assert.Equal(t, "cl-9", acts[0].ClTRID)
	assert.Equal(t, "sv-9", acts[0].SvTRID)
	assert.Empty(t, queued(r, "reg-a"))
	assert.Empty(t, queued(r, "reg-b"))
	require.NoError(t, r.CheckInvariants())
	require.Len(t, r.Snapshot().Pending, 1)
	assert.Empty(t, r.Snapshot().Transfers)
	require.NoError(t, r.Reset(Options{PendingActions: PendingTransfer, Clock: r.clock}, Snapshot{}))
	assert.Empty(t, r.PendingActions())
}

func TestPendingTransferApprove(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingTransfer, TransferWindow: 10 * time.Minute})
	_, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	r.clock.Advance(4 * time.Minute)
	approved := r.clock.Now()
	require.NoError(t, r.ApprovePending("example.com"))
	d := r.domains["example.com"]
	require.NotNil(t, d.Transfer)
	assert.Equal(t, TrPending, d.Transfer.Status)
	assert.Equal(t, approved, d.Transfer.ReDate)
	assert.Equal(t, approved.Add(10*time.Minute), d.Transfer.AcDate)
	assert.Equal(t, 12, d.Transfer.Months)
	assert.Contains(t, d.Statuses, "pendingTransfer")
	assert.Empty(t, r.PendingActions())
	require.NoError(t, r.CheckInvariants())

	qa, qb := queued(r, "reg-a"), queued(r, "reg-b")
	require.Len(t, qa, 1)
	require.Len(t, qb, 2)
	require.NotNil(t, qb[1].Pan)
	assert.True(t, qb[1].Pan.Result)
	assert.Equal(t, "cl-9", qb[1].Pan.ClTRID)
	assert.Equal(t, "sv-9", qb[1].Pan.SvTRID)

	// the losing registrar approves as in the normal flow
	tv, err := r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrClientApproved, tv.Status)
	assert.Equal(t, "reg-b", r.domains["example.com"].ClID)
}

func TestPendingTransferApproveWindowAutoApproves(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingTransfer, TransferWindow: 10 * time.Minute})
	_, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	r.clock.Advance(time.Hour) // no window runs during the gate
	require.NoError(t, r.ApprovePending("example.com"))
	assert.Equal(t, "reg-a", r.domains["example.com"].ClID)
	r.clock.Advance(11 * time.Minute)
	r.mu.Lock()
	r.expireLocked(r.clock.Now())
	r.mu.Unlock()
	assert.Equal(t, "reg-b", r.domains["example.com"].ClID)
	assert.Equal(t, TrServerApproved, r.domains["example.com"].Transfer.Status)
}

func TestPendingTransferApproveImmediate(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingTransfer, TransferImmediate: true})
	_, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	assert.Equal(t, "reg-a", r.domains["example.com"].ClID)
	require.NoError(t, r.ApprovePending("example.com"))
	assert.Equal(t, "reg-b", r.domains["example.com"].ClID)
	assert.Equal(t, TrServerApproved, r.domains["example.com"].Transfer.Status)
	require.NoError(t, r.CheckInvariants())
}

func TestPendingTransferDeny(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingTransfer})
	_, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	require.NoError(t, r.DenyPending("example.com"))
	d := r.domains["example.com"]
	assert.NotContains(t, d.Statuses, "pendingTransfer")
	assert.Nil(t, d.Transfer)
	assert.Empty(t, queued(r, "reg-a"))
	qb := queued(r, "reg-b")
	require.Len(t, qb, 1)
	require.NotNil(t, qb[0].Pan)
	assert.False(t, qb[0].Pan.Result)
	assert.Nil(t, qb[0].Transfer)
	assert.Equal(t, "cl-9", qb[0].Pan.ClTRID)
	require.NoError(t, r.CheckInvariants())
	// a new request is possible again
	_, err = gateReq(r, "reg-b")
	require.NoError(t, err)
}

func TestPendingTransferGateBlocksEverything(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingTransfer})
	reqAt := r.clock.Now()
	_, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	r.clock.Advance(time.Minute)
	for _, who := range []string{"reg-a", "reg-b"} {
		v, err := r.TransferQuery(who, "example.com")
		require.NoError(t, err)
		assert.Equal(t, TrPending, v.Status)
		assert.Equal(t, reqAt, v.ReDate)
	}
	_, err = r.TransferQuery("reg-c", "example.com")
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)

	_, err = gateReq(r, "reg-b")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	for name, call := range map[string]func() error{
		"approve": func() error { _, err := r.TransferApprove("reg-a", "example.com"); return err },
		"reject":  func() error { _, err := r.TransferReject("reg-a", "example.com"); return err },
		"cancel":  func() error { _, err := r.TransferCancel("reg-b", "example.com"); return err },
		"update": func() error {
			_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
			return err
		},
		"renew": func() error {
			_, err := r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: "2027-01-15", Period: "1"})
			return err
		},
		"delete": func() error { _, err := r.DeleteDomain("reg-a", "example.com"); return err },
	} {
		assert.Equal(t, KindProhibited, storeErr(t, call()).Kind, name)
	}
}

func TestPendingTransferBitUnset(t *testing.T) {
	r := xferFixture(t, Options{PendingActions: PendingRenew | PendingUpdate})
	_, err := gateReq(r, "reg-b")
	require.NoError(t, err)
	assert.Empty(t, r.PendingActions())
	require.NotNil(t, r.domains["example.com"].Transfer)
	assert.Equal(t, TrPending, r.domains["example.com"].Transfer.Status)
}
