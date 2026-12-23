//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const allReg = PollRegistryLock | PollRegistryUnlock | PollSuspend | PollReinstate

func lockKind(t *testing.T, err error) Kind {
	t.Helper()
	var e *Error
	require.ErrorAs(t, err, &e)
	return e.Kind
}

func TestLockAddsAllAndQueuesOne(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollEvents: allReg})
	require.NoError(t, r.LockDomain("example.com"))
	d := r.domains["example.com"]
	assert.True(t, d.RegistryLock)
	assert.Equal(t, lockStatuses, d.LockAdded)
	assert.Equal(t, lockStatuses, d.Statuses)
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, "Registry lock applied to domain example.com.", q[0].Text)
	assert.Nil(t, q[0].Pan)
	require.NoError(t, r.CheckInvariants())
	require.NoError(t, r.UnlockDomain("example.com"))
	assert.Empty(t, r.domains["example.com"].Statuses)
	assert.Len(t, queued(r, "reg-a"), 2)
}

func TestLockOwnsOnlyMissing(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollEvents: allReg})
	require.NoError(t, r.SetServerStatus("example.com", "serverUpdateProhibited"))
	require.NoError(t, r.LockDomain("example.com"))
	assert.Equal(t, []string{"serverDeleteProhibited", "serverTransferProhibited"}, r.domains["example.com"].LockAdded)
	require.NoError(t, r.UnlockDomain("example.com"))
	assert.Equal(t, []string{"serverUpdateProhibited"}, r.domains["example.com"].Statuses)
}

func TestLockPolicyErrors(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollEvents: allReg})
	assert.Equal(t, KindPolicy, lockKind(t, r.UnlockDomain("example.com")))
	assert.Equal(t, KindPolicy, lockKind(t, r.ReinstateDomain("example.com")))
	require.NoError(t, r.LockDomain("example.com"))
	require.NoError(t, r.SuspendDomain("example.com"))
	n := r.nextMsg
	assert.Equal(t, KindPolicy, lockKind(t, r.LockDomain("example.com")))
	assert.Equal(t, KindPolicy, lockKind(t, r.SuspendDomain("example.com")))
	assert.Equal(t, n, r.nextMsg)
	assert.Equal(t, KindNotFound, lockKind(t, r.LockDomain("nope.example")))
}

func TestSuspendHoldOwnership(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollEvents: allReg})
	require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
	require.NoError(t, r.SuspendDomain("example.com"))
	assert.False(t, r.domains["example.com"].HoldAdded)
	require.NoError(t, r.ReinstateDomain("example.com"))
	assert.Contains(t, r.domains["example.com"].Statuses, "serverHold")
	require.NoError(t, r.ClearServerStatus("example.com", "serverHold"))

	require.NoError(t, r.SuspendDomain("example.com"))
	assert.Contains(t, r.domains["example.com"].Statuses, "serverHold")
	require.NoError(t, r.ReinstateDomain("example.com"))
	assert.NotContains(t, r.domains["example.com"].Statuses, "serverHold")
}

func TestClearOwnedStatusRefused(t *testing.T) {
	r := exReg(t, ExDateOff, Options{})
	require.NoError(t, r.SetServerStatus("example.com", "serverUpdateProhibited"))
	require.NoError(t, r.LockDomain("example.com"))
	err := r.ClearServerStatus("example.com", "serverDeleteProhibited")
	assert.Equal(t, KindPolicy, lockKind(t, err))
	assert.Contains(t, err.Error(), "held by registry lock, use unlock")
	require.NoError(t, r.ClearServerStatus("example.com", "serverUpdateProhibited"))
	require.NoError(t, r.SuspendDomain("example.com"))
	err = r.ClearServerStatus("example.com", "serverHold")
	assert.Contains(t, err.Error(), "held by suspension, use reinstate")
}

func TestRegistryEventsTemplatesAndPanData(t *testing.T) {
	r := exReg(t, ExDateOff, Options{
		PollEvents: allReg, PollEventPanData: true,
		PollTemplates: map[string]string{"registry_lock": "{name}|{registrar}|{status}|{date}"},
	})
	require.NoError(t, r.LockDomain("example.com"))
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, "example.com|reg-a|serverDeleteProhibited,serverTransferProhibited,serverUpdateProhibited|"+ymd(r.clock.Now()), q[0].Text)
	require.NotNil(t, q[0].Pan)
	assert.Equal(t, "example.com", q[0].Pan.Name)
	assert.True(t, q[0].Pan.Result)
	assert.Equal(t, r.clock.Now(), q[0].Pan.Date)
}

func TestRegistryEventsDisabledClass(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollEvents: PollSuspend})
	require.NoError(t, r.LockDomain("example.com"))
	assert.True(t, r.domains["example.com"].RegistryLock)
	assert.Empty(t, r.queues)
}

func TestLockPendingDeleteAndBlocksClient(t *testing.T) {
	r := exReg(t, ExDateOff, Options{RGP: true})
	require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, KindProhibited, lockKind(t, r.LockDomain("example.com")))

	r2 := exReg(t, ExDateOff, Options{})
	require.NoError(t, r2.SuspendDomain("example.com"))
	_, err = r2.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	require.NoError(t, err)

	require.NoError(t, r2.LockDomain("example.com"))
	_, err = r2.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientUpdateProhibited"}})
	assert.Equal(t, KindProhibited, lockKind(t, err))
	_, err = r2.DeleteDomain("reg-a", "example.com")
	assert.Equal(t, KindProhibited, lockKind(t, err))
}
