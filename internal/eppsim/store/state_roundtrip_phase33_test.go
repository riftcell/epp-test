//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotLoadWithdrawn(t *testing.T) {
	o := Options{WithdrawRegistrar: "nic.at"}
	r := wdReg(t, o)
	mustDomain(t, r, "reg-a", "example.com")
	_, err := r.WithdrawDomain("reg-a", "example.com", true)
	require.NoError(t, err)
	snap := r.Snapshot()
	require.Len(t, snap.Domains, 1)
	assert.True(t, snap.Domains[0].Withdrawn)
	require.NotNil(t, snap.Domains[0].ZD)
	assert.True(t, *snap.Domains[0].ZD)

	r2 := newReg(t, o)
	require.NoError(t, r2.Load(snap))
	assert.Equal(t, snap, r2.Snapshot())
	require.NoError(t, r2.CheckInvariants())

	t.Run("wrong clID", func(t *testing.T) {
		bad := r.Snapshot()
		bad.Domains[0].ClID = "reg-a"
		assert.Error(t, newReg(t, o).Load(bad))
	})
	t.Run("zd without withdrawn", func(t *testing.T) {
		bad := r.Snapshot()
		bad.Domains[0].Withdrawn = false
		err := newReg(t, o).Load(bad)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "zd requires withdrawn")
	})
	t.Run("no pseudo registrar", func(t *testing.T) {
		assert.Error(t, newReg(t, Options{}).Load(r.Snapshot()))
	})
}

func TestSnapshotLoadTransferExt(t *testing.T) {
	o := Options{TransferWindow: time.Minute, HostAttr: true}
	r := extFixture(t, o)
	e := goodExt()
	e.NS = nil
	e.NSAttr = []HostAttrInput{{Name: "ns1.other.net", Addrs: []HostAddrInput{{IP: "v4", Value: "192.0.2.1"}}}, {Name: "ns2.other.net"}}
	_, err := extReq(r, e)
	require.NoError(t, err)
	snap := r.Snapshot()
	require.Len(t, snap.Transfers, 1)
	x := snap.Transfers[0].Ext
	require.NotNil(t, x)
	assert.Equal(t, "rb1", x.Registrant)
	assert.Equal(t, []string{"ns3.other.net"}, x.NSEntry)
	require.Len(t, x.NSAttr, 2)
	assert.Equal(t, []string{"192.0.2.1"}, x.NSAttr[0].Addrs)

	r2 := newReg(t, o)
	require.NoError(t, r2.Load(snap))
	assert.Equal(t, snap, r2.Snapshot())

	// hostAttr payload loads even when the option is off (syntax only)
	r3 := newReg(t, Options{TransferWindow: time.Minute})
	require.NoError(t, r3.Load(snap))

	// deep copy
	x.NSEntry[0] = "changed"
	assert.Equal(t, []string{"ns3.other.net"}, r.Snapshot().Transfers[0].Ext.NSEntry)

	t.Run("bad contact type", func(t *testing.T) {
		bad := r.Snapshot()
		bad.Transfers[0].Ext.Contacts = []DomainContact{{Type: "owner", ID: "tb1"}}
		assert.Error(t, newReg(t, o).Load(bad))
	})
	t.Run("nackReason", func(t *testing.T) {
		s := r.Snapshot()
		s.Transfers[0].NackReason = 3
		r4 := newReg(t, o)
		require.NoError(t, r4.Load(s))
		assert.Equal(t, 3, r4.Snapshot().Transfers[0].NackReason)
		s.Transfers[0].NackReason = 9
		assert.Error(t, newReg(t, o).Load(s))
	})
}

func TestLoadEmptyContactAuthInfo(t *testing.T) {
	snap := Snapshot{Contacts: []SnapContact{{
		ID: "c1234", ClID: "reg-a", CrDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Email: "a@example.com",
		Postal: []PostalInfo{{Type: "int", Name: "N", Addr: Addr{City: "Wien", CC: "AT"}}},
	}}}
	r := newReg(t, Options{AllowEmptyContactAuthInfo: true})
	require.NoError(t, r.Load(snap))
	assert.Equal(t, "", r.Snapshot().Contacts[0].AuthInfo)

	r2 := newReg(t, Options{})
	require.NoError(t, r2.Load(snap))
	assert.NotEmpty(t, r2.Snapshot().Contacts[0].AuthInfo)
}

func TestSnapshotUnchangedWithoutPhase33Fields(t *testing.T) {
	r := wdReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	d := r.Snapshot().Domains[0]
	assert.False(t, d.Withdrawn)
	assert.Nil(t, d.ZD)
	assert.Empty(t, d.NSAttr)
}
