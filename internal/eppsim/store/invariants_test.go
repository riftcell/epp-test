//go:build unit

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildInvariantReg builds a registry through the public API only.
func buildInvariantReg(t *testing.T) *Registry {
	t.Helper()
	r := newReg(t, Options{DeleteGrace: time.Hour})
	mustRegistrant(t, r, "regc1")
	mustRegistrant(t, r, "techc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{
		Name: "example.com", Registrant: "regc1",
		Contacts: []DomainContact{{Type: "tech", ID: "techc1"}},
	})
	require.NoError(t, err)
	for _, n := range []string{"ns1.ext.net", "ns2.ext.net"} {
		_, err = r.CreateHost("reg-a", HostCreate{Name: n})
		require.NoError(t, err)
	}
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{{IP: "v4", Value: "192.0.2.1"}}})
	require.NoError(t, err)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddNS: []string{"ns1.example.com", "ns1.ext.net"}})
	require.NoError(t, err)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: "2027-01-15", Period: "1", PeriodUnit: "y"})
	require.NoError(t, err)
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "other.org", Registrant: "regc1"})
	require.NoError(t, err)
	pending, err := r.DeleteDomain("reg-a", "other.org")
	require.NoError(t, err)
	require.True(t, pending)
	return r
}

func TestCheckInvariantsClean(t *testing.T) {
	r := buildInvariantReg(t)
	require.NoError(t, r.CheckInvariants())
}

func TestCheckInvariantsDetects(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(r *Registry)
		want    string
	}{
		{"ds duplicate", func(r *Registry) {
			d := r.domains["example.com"]
			rec := DSRecord{1, 3, 1, d40}
			d.DS, d.MaxSigLife = []DSRecord{rec, rec}, 0
		}, "ds duplicate"},
		{"ds syntax", func(r *Registry) {
			r.domains["example.com"].DS = []DSRecord{{70000, 3, 1, d40}}
		}, "ds syntax"},
		{"ds lower-case digest", func(r *Registry) {
			r.domains["example.com"].DS = []DSRecord{{1, 3, 1, strings.ToLower(d40)}}
		}, "not upper-case"},
		{"ds count", func(r *Registry) {
			r.maxDS = 1
			r.domains["example.com"].DS = []DSRecord{{1, 3, 1, d40}, {2, 3, 1, d40}}
		}, "ds count"},
		{"maxSigLife without ds", func(r *Registry) { r.domains["example.com"].MaxSigLife = 5 }, "maxSigLife"},
		{"maxSigLife negative", func(r *Registry) {
			d := r.domains["example.com"]
			d.DS, d.MaxSigLife = []DSRecord{{1, 3, 1, d40}}, -1
		}, "maxSigLife"},
		{"missing contactRefs", func(r *Registry) { delete(r.contactRefs, "regc1") }, "contactRefs"},
		{"stored derived status", func(r *Registry) {
			d := r.domains["example.com"]
			d.Statuses = append(d.Statuses, "ok")
		}, "derived status"},
		{"stale host pointer", func(r *Registry) {
			h := r.hosts["ns1.ext.net"]
			h2 := *h
			r.hosts["ns1.ext.net"] = &h2
		}, "stale host pointer"},
		{"orphaned glue", func(r *Registry) {
			d := r.domains["example.com"]
			r.unlinkDomain(d)
			delete(r.domains, "example.com")
		}, "orphaned glue"},
		{"truncated NS", func(r *Registry) {
			d := r.domains["example.com"]
			d.NS = d.NS[:1]
		}, "nameserver count"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := buildInvariantReg(t)
			tc.corrupt(r)
			err := r.CheckInvariants()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestCheckInvariantsRGP(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(r *Registry, d *Domain)
		want    string
	}{
		{"rgp without pendingDelete", func(_ *Registry, d *Domain) {
			d.Statuses, d.DeleteAt = nil, time.Time{}
		}, "rgp/pendingDelete"},
		{"pendingDelete without rgp", func(_ *Registry, d *Domain) { d.RGP = nil }, "rgp missing"},
		{"rgp while off", func(r *Registry, _ *Domain) { r.rgp = false }, "rgp disabled"},
		{"unknown status", func(_ *Registry, d *Domain) { d.RGP = &RGPState{Status: "bogus"} }, "rgp status"},
		{"pendingRestore zero resTime", func(_ *Registry, d *Domain) { d.RGP = &RGPState{Status: RGPPendingRestore} }, "rgp resTime"},
		{"resTime in other state", func(_ *Registry, d *Domain) { d.RGP.ResTime = d.DeleteAt }, "rgp resTime"},
		{"pendingDelete zero pdStart", func(_ *Registry, d *Domain) { d.RGP = &RGPState{Status: RGPPendingDelete} }, "rgp pdStart"},
		{"resTime before deleteAt", func(_ *Registry, d *Domain) {
			d.RGP = &RGPState{Status: RGPPendingRestore, ResTime: d.DeleteAt.Add(-time.Hour)}
		}, "rgp dates"},
		{"pdStart before deleteAt", func(_ *Registry, d *Domain) {
			d.RGP = &RGPState{Status: RGPPendingDelete, PDStart: d.DeleteAt.Add(-time.Hour)}
		}, "rgp dates"},
		{"stale nextPurge", func(r *Registry, d *Domain) { r.nextPurge = d.DeleteAt.Add(100 * 24 * time.Hour) }, "nextPurge"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newReg(t, Options{RGP: true})
			mustDomain(t, r, "reg-a", "example.com")
			_, err := r.DeleteDomain("reg-a", "example.com")
			require.NoError(t, err)
			require.NoError(t, r.CheckInvariants())
			tc.corrupt(r, r.domains["example.com"])
			err = r.CheckInvariants()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// buildTransferInvariantReg: p.example pending (reg-b requested), a.example approved to reg-b,
// r.example rejected (still reg-a). Public API only.
func buildTransferInvariantReg(t *testing.T) *Registry {
	t.Helper()
	r := newReg(t, Options{TransferWindow: 15 * time.Second, MaxQueue: 50})
	mustRegistrant(t, r, "regc1")
	for _, n := range []string{"p.example", "a.example", "r.example"} {
		_, err := r.CreateDomain("reg-a", DomainCreate{Name: n, Registrant: "regc1", AuthInfo: "pw-" + n})
		require.NoError(t, err)
	}
	for _, n := range []string{"p.example", "a.example", "r.example"} {
		pw := "pw-" + n
		_, err := r.TransferRequest("reg-b", DomainTransferReq{Name: n, AuthInfo: &pw})
		require.NoError(t, err)
	}
	_, err := r.TransferApprove("reg-a", "a.example")
	require.NoError(t, err)
	_, err = r.TransferReject("reg-a", "r.example")
	require.NoError(t, err)
	return r
}

func TestCheckInvariantsTransferClean(t *testing.T) {
	r := buildTransferInvariantReg(t)
	require.NoError(t, r.CheckInvariants())
	assert.NotEmpty(t, r.queues)
}

func TestCheckInvariantsTransferDetects(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(r *Registry)
		want    string
	}{
		{"status without record", func(r *Registry) {
			r.domains["r.example"].Statuses = []string{"pendingTransfer"}
		}, "pendingTransfer/record"},
		{"record without status", func(r *Registry) {
			r.domains["p.example"].Statuses = nil
		}, "pendingTransfer/record"},
		{"pending AcID != ClID", func(r *Registry) {
			r.domains["p.example"].Transfer.AcID = "reg-c"
		}, "transfer record"},
		{"pending ReID == ClID", func(r *Registry) {
			r.domains["p.example"].Transfer.ReID = "reg-a"
		}, "transfer record"},
		{"months zero", func(r *Registry) {
			r.domains["p.example"].Transfer.Months = 0
		}, "transfer record"},
		{"approved ReID != ClID", func(r *Registry) {
			r.domains["a.example"].Transfer.ReID = "reg-c"
		}, "transfer record"},
		{"rejected AcID != ClID", func(r *Registry) {
			r.domains["r.example"].Transfer.AcID = "reg-c"
		}, "transfer record"},
		{"pendingTransfer + pendingDelete", func(r *Registry) {
			d := r.domains["p.example"]
			d.Statuses = []string{"pendingDelete", "pendingTransfer"}
			d.DeleteAt = r.clock.Now()
		}, "pendingTransfer combination"},
		{"nextTransfer too late", func(r *Registry) {
			r.nextTransfer = r.nextTransfer.Add(time.Hour)
		}, "nextTransfer"},
		{"nextTransfer with window 0", func(r *Registry) {
			r.transferWindow = 0
		}, "nextTransfer"},
		{"queue too long", func(r *Registry) {
			r.maxQueue = 1
			r.queues["reg-a"] = append(r.queues["reg-a"], Message{ID: r.nextMsg + 1})
			r.nextMsg++
		}, "poll queue"},
		{"non-increasing msgIDs", func(r *Registry) {
			q := r.queues["reg-a"]
			q[0], q[1] = q[1], q[0]
		}, "poll queue"},
		{"msgID beyond counter", func(r *Registry) {
			r.nextMsg = 1
		}, "poll queue"},
		{"duplicate msgID across queues", func(r *Registry) {
			r.queues["reg-c"] = []Message{{ID: r.queues["reg-a"][0].ID}}
		}, "poll queue"},
		{"empty queue stored", func(r *Registry) {
			r.queues["reg-c"] = []Message{}
		}, "poll queue"},
		{"trDate before crDate", func(r *Registry) {
			d := r.domains["a.example"]
			d.TrDate = d.CrDate.Add(-time.Hour)
		}, "dates"},
		{"trDate without record", func(r *Registry) {
			d := r.domains["p.example"]
			d.Transfer = nil
			d.Statuses = nil
			d.TrDate = d.CrDate.Add(time.Hour)
		}, "trDate without transfer record"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := buildTransferInvariantReg(t)
			tc.corrupt(r)
			err := r.CheckInvariants()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
