//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func extContact(t *testing.T, r *Registry, clID, id string) {
	t.Helper()
	_, err := r.CreateContact(clID, ContactCreate{
		ID:       id,
		Postal:   []PostalInfoInput{{Type: "int", Name: sp("Holder"), Addr: &AddrInput{City: sp("Berlin"), CC: sp("DE")}}},
		Email:    sp("h@example.com"),
		AuthInfo: sp("pw-" + id),
	})
	require.NoError(t, err)
}

// extFixture: reg-a owns example.com; reg-b owns contacts rb1, tb1 and hosts ns1.other.net, ns2.other.net.
func extFixture(t *testing.T, o Options) *Registry {
	t.Helper()
	r := xferFixture(t, o)
	extContact(t, r, "reg-b", "rb1")
	extContact(t, r, "reg-b", "tb1")
	for _, h := range []string{"ns1.other.net", "ns2.other.net"} {
		_, err := r.CreateHost("reg-b", HostCreate{Name: h})
		require.NoError(t, err)
	}
	return r
}

func goodExt() *TransferExt {
	return &TransferExt{
		NS:         []string{"ns1.other.net", "ns2.other.net"},
		Registrant: "rb1",
		Contacts:   []DomainContact{{Type: "tech", ID: "tb1"}},
		NSEntry:    []string{"ns3.other.net"},
	}
}

func extReq(r *Registry, e *TransferExt) (TransferView, error) {
	pw := "pw-ex"
	return r.TransferRequest("reg-b", DomainTransferReq{Name: "example.com", AuthInfo: &pw, Ext: e})
}

func assertApplied(t *testing.T, r *Registry) {
	t.Helper()
	v, _, err := r.InfoDomain("reg-b", "example.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, "reg-b", v.ClID)
	assert.Equal(t, "rb1", v.Registrant)
	assert.Equal(t, []DomainContact{{Type: "tech", ID: "tb1"}}, v.Contacts)
	assert.Equal(t, []string{"ns1.other.net", "ns2.other.net"}, v.NS)
	require.NoError(t, r.CheckInvariants())
}

func TestTransferExtAppliedOnAllPaths(t *testing.T) {
	t.Run("explicit approve", func(t *testing.T) {
		r := extFixture(t, Options{TransferWindow: time.Minute})
		_, err := extReq(r, goodExt())
		require.NoError(t, err)
		_, err = r.TransferApprove("reg-a", "example.com")
		require.NoError(t, err)
		assertApplied(t, r)
		assert.Equal(t, 1, r.contactLinks("rb1"))
	})
	t.Run("auto approve", func(t *testing.T) {
		r := extFixture(t, Options{TransferWindow: time.Minute})
		_, err := extReq(r, goodExt())
		require.NoError(t, err)
		r.clock.Advance(2 * time.Minute)
		assertApplied(t, r)
	})
	t.Run("immediate", func(t *testing.T) {
		r := extFixture(t, Options{TransferImmediate: true})
		_, err := extReq(r, goodExt())
		require.NoError(t, err)
		assertApplied(t, r)
	})
	t.Run("pending action approve", func(t *testing.T) {
		r := extFixture(t, Options{PendingActions: PendingTransfer, TransferImmediate: true})
		e := goodExt()
		_, err := extReq(r, e)
		require.NoError(t, err)
		e.NS[0] = "mutated.other.net" // the stored payload is a deep copy
		require.NoError(t, r.ApprovePending("example.com"))
		assertApplied(t, r)
	})
}

// contactLinks counts domains referencing the contact (test helper reading the reference model).
func (r *Registry) contactLinks(id string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, d := range r.domains {
		if d.Registrant == id {
			n++
		}
		for _, c := range d.Contacts {
			if c.ID == id {
				n++
			}
		}
	}
	return n
}

func TestTransferExtSkipsUnappliable(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*Registry, *TransferExt)
		want func(*testing.T, DomainView)
	}{
		{"foreign registrant", func(_ *Registry, e *TransferExt) { e.Registrant = "regc1" }, func(t *testing.T, v DomainView) { assert.Equal(t, "regc1", v.Registrant) }},
		{"missing registrant", func(_ *Registry, e *TransferExt) { e.Registrant = "nope" }, func(t *testing.T, v DomainView) { assert.Equal(t, "regc1", v.Registrant) }},
		{"foreign contact", func(_ *Registry, e *TransferExt) { e.Contacts = []DomainContact{{Type: "tech", ID: "regc1"}} }, func(t *testing.T, v DomainView) { assert.Empty(t, v.Contacts) }},
		{"missing host", func(_ *Registry, e *TransferExt) { e.NS = []string{"ns1.other.net", "gone.other.net"} }, func(t *testing.T, v DomainView) { assert.Empty(t, v.NS) }},
		{"one host", func(_ *Registry, e *TransferExt) { e.NS = []string{"ns1.other.net"} }, func(t *testing.T, v DomainView) { assert.Empty(t, v.NS) }},
		{"registrant deleted", func(r *Registry, _ *TransferExt) {
			err := r.DeleteContact("reg-b", "rb1")
			require.NoError(t, err)
		}, func(t *testing.T, v DomainView) {
			assert.Equal(t, "regc1", v.Registrant)
			assert.Equal(t, []string{"ns1.other.net", "ns2.other.net"}, v.NS)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := extFixture(t, Options{TransferWindow: time.Minute})
			e := goodExt()
			tc.mut(r, e)
			_, err := extReq(r, e)
			require.NoError(t, err)
			_, err = r.TransferApprove("reg-a", "example.com")
			require.NoError(t, err)
			v, _, err := r.InfoDomain("reg-b", "example.com", nil, "")
			require.NoError(t, err)
			assert.Equal(t, "reg-b", v.ClID)
			tc.want(t, v)
			require.NoError(t, r.CheckInvariants())
		})
	}
}

func TestTransferExtHostAttr(t *testing.T) {
	e := &TransferExt{NSAttr: []HostAttrInput{{Name: "a.other.net"}, {Name: "b.other.net"}}}
	t.Run("off", func(t *testing.T) {
		r := extFixture(t, Options{TransferImmediate: true})
		_, err := extReq(r, e)
		require.NoError(t, err)
		v := infoClID(t, r, "example.com")
		assert.Empty(t, v.NSAttr)
	})
	t.Run("on", func(t *testing.T) {
		r := extFixture(t, Options{TransferImmediate: true, HostAttr: true})
		_, err := extReq(r, e)
		require.NoError(t, err)
		v, _, err := r.InfoDomain("reg-b", "example.com", nil, "")
		require.NoError(t, err)
		require.Len(t, v.NSAttr, 2)
		assert.Empty(t, v.NS)
		require.NoError(t, r.CheckInvariants())
	})
}

func TestTransferExtNSEntryStored(t *testing.T) {
	r := extFixture(t, Options{TransferWindow: time.Minute})
	_, err := extReq(r, &TransferExt{NSEntry: []string{"ns9.other.net"}})
	require.NoError(t, err)
	snap := r.Snapshot()
	require.Len(t, snap.Transfers, 1)
	assert.Equal(t, []string{"ns9.other.net"}, snap.Transfers[0].Ext.NSEntry)
	_, err = r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	d := r.domains["example.com"]
	require.NotNil(t, d.Transfer.Ext)
	assert.Equal(t, []string{"ns9.other.net"}, d.Transfer.Ext.NSEntry)
	assert.Equal(t, "regc1", d.Registrant)
	assert.Empty(t, d.NS)
}

func TestTransferRejectReason(t *testing.T) {
	r := extFixture(t, Options{TransferWindow: time.Minute})
	_, err := extReq(r, nil)
	require.NoError(t, err)
	_, err = r.TransferRejectReason("reg-a", "example.com", 3)
	require.NoError(t, err)
	assert.Equal(t, 3, r.domains["example.com"].Transfer.NackReason)
	assert.Contains(t, texts(r, "reg-b"), "Transfer rejected. (nackReason 3)")

	r = extFixture(t, Options{TransferWindow: time.Minute})
	_, err = extReq(r, nil)
	require.NoError(t, err)
	_, err = r.TransferReject("reg-a", "example.com")
	require.NoError(t, err)
	assert.Zero(t, r.domains["example.com"].Transfer.NackReason)
	assert.Contains(t, texts(r, "reg-b"), MsgTransferRejected)
}

func TestClonePendingDeepCopiesExt(t *testing.T) {
	e := goodExt()
	p := &PendingAction{Transfer: &DomainTransferReq{Ext: e}}
	c := clonePending(p)
	e.NS[0] = "x"
	e.NSEntry[0] = "y"
	assert.Equal(t, "ns1.other.net", c.Transfer.Ext.NS[0])
	assert.Equal(t, "ns3.other.net", c.Transfer.Ext.NSEntry[0])
}
