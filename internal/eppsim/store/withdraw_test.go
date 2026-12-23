//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func wdReg(t *testing.T, o Options) *Registry {
	t.Helper()
	o.WithdrawRegistrar = "nic.at"
	return newReg(t, o)
}

func TestWithdrawMovesDomainAndHosts(t *testing.T) {
	r := wdReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	_, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{{IP: "v4", Value: "192.0.2.1"}}})
	require.NoError(t, err)
	before := r.domains["example.com"].Registrant
	v, err := r.WithdrawDomain("reg-a", "example.com", true)
	require.NoError(t, err)
	assert.Equal(t, "nic.at", v.ClID)
	assert.True(t, v.Withdrawn)
	require.NotNil(t, v.ZD)
	assert.True(t, *v.ZD)
	assert.Equal(t, "nic.at", r.hosts["ns1.example.com"].ClID)
	assert.Equal(t, before, r.domains["example.com"].Registrant)
	require.NoError(t, r.CheckInvariants())

	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	qKind(t, err, KindNotSponsor)
	got, _, err := r.InfoDomain("nic.at", "example.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, "nic.at", got.ClID)
}

func TestWithdrawRefusals(t *testing.T) {
	r := wdReg(t, Options{ScheduledDelete: true, ScheduledDeleteLocks: true})
	_, err := r.WithdrawDomain("reg-a", "nope.com", false)
	qKind(t, err, KindNotFound)
	mustDomain(t, r, "reg-a", "example.com")
	_, err = r.WithdrawDomain("reg-b", "example.com", false)
	qKind(t, err, KindNotSponsor)
	_, err = r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{AtExpiry: true})
	require.NoError(t, err)
	_, err = r.WithdrawDomain("reg-a", "example.com", false)
	qKind(t, err, KindProhibited)
}

func TestWithdrawRefusedInQuarantineAndTransfer(t *testing.T) {
	r := wdReg(t, Options{Quarantine: qDur})
	qQuarantined(t, r)
	_, err := r.WithdrawDomain("reg-a", "example.com", false)
	qKind(t, err, KindProhibited)

	r2 := wdReg(t, Options{TransferWindow: 5 * day})
	mustDomain(t, r2, "reg-a", "example.com")
	pw := r2.domains["example.com"].AuthInfo
	_, err = r2.TransferRequest("reg-b", DomainTransferReq{Name: "example.com", AuthInfo: &pw})
	require.NoError(t, err)
	_, err = r2.WithdrawDomain("reg-a", "example.com", false)
	qKind(t, err, KindProhibited)
}

func TestWithdrawUnconfigured(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	_, err := r.WithdrawDomain("reg-a", "example.com", false)
	require.Error(t, err)
}
