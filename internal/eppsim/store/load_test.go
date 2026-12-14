//go:build unit

package store

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

var loadNow = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func loadReg(o Options) *Registry {
	o.Clock = simtime.New(loadNow)
	return New(o)
}

func snapContact(id string) SnapContact {
	return SnapContact{
		ID: id, ClID: "reg-a", CrDate: loadNow.Add(-time.Hour), Email: "a@example.com",
		Postal: []PostalInfo{{Type: "int", Name: "N", Addr: Addr{City: "Berlin", CC: "DE"}}},
	}
}

func baseSnap() Snapshot {
	return Snapshot{
		Contacts: []SnapContact{snapContact("con1")},
		Hosts: []SnapHost{{
			Name: "ns1.a.example", ClID: "reg-a", CrDate: loadNow.Add(-time.Hour),
			Addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1")},
		}},
		Domains: []SnapDomain{{
			Name: "a.example", ClID: "reg-a", CrDate: loadNow.Add(-time.Hour),
			ExDate: loadNow.Add(24 * time.Hour), Registrant: "con1", NS: []string{"ns1.a.example"},
		}},
	}
}

func TestLoadEmpty(t *testing.T) {
	r := loadReg(Options{})
	require.NoError(t, r.Load(Snapshot{}))
	require.NoError(t, r.CheckInvariants())
}

func TestLoadROIDsAndLinks(t *testing.T) {
	r := loadReg(Options{})
	require.NoError(t, r.Load(baseSnap()))
	require.NoError(t, r.CheckInvariants())
	c, _, err := r.InfoContact("reg-a", "con1", nil)
	require.NoError(t, err)
	assert.Equal(t, "C1-MOCK", c.ROID)
	assert.True(t, c.Linked)
	h, err := r.InfoHost("ns1.a.example")
	require.NoError(t, err)
	assert.Equal(t, "H1-MOCK", h.ROID)
	assert.True(t, h.Linked)
	d, _, err := r.InfoDomain("reg-a", "a.example", nil, "")
	require.NoError(t, err)
	assert.Equal(t, "1-MOCK", d.ROID)
	assert.Equal(t, []string{"ns1.a.example"}, d.NS)
}

func TestLoadNoPolicy(t *testing.T) {
	s := baseSnap()
	s.Domains[0].Statuses = []string{"serverUpdateProhibited", "clientHold"}
	s.Domains[0].CrDate = loadNow.Add(-96 * time.Hour)
	s.Domains[0].ExDate = loadNow.Add(-48 * time.Hour) // past exDate
	r := loadReg(Options{})
	require.NoError(t, r.Load(s))
	require.NoError(t, r.CheckInvariants())
	assert.Equal(t, []string{"clientHold", "serverUpdateProhibited"}, r.domains["a.example"].Statuses)
}

func TestLoadPendingDelete(t *testing.T) {
	s := baseSnap()
	s.Domains[0].Statuses = []string{"pendingDelete"}
	r := loadReg(Options{DeleteGrace: time.Hour})
	require.NoError(t, r.Load(s))
	assert.Equal(t, loadNow, r.domains["a.example"].DeleteAt)
	s.Domains[0].Statuses = []string{"pendingDelete", "clientDeleteProhibited"}
	r2 := loadReg(Options{})
	require.Error(t, r2.Load(s))
}

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		name string
		mut  func(s *Snapshot)
		want []string
	}{
		{"registrant", func(s *Snapshot) { s.Domains[0].Registrant = "missing" },
			[]string{`domain "a.example": registrant: contact "missing" does not exist`}},
		{"ns", func(s *Snapshot) { s.Domains[0].NS = []string{"ns9.nowhere.example"} },
			[]string{`domain "a.example": ns: host "ns9.nowhere.example" does not exist`}},
		{"contact id", func(s *Snapshot) { s.Contacts[0].ID = "ab" }, []string{`contact "ab": id:`}},
		{"voice", func(s *Snapshot) { s.Contacts[0].Voice = &Phone{Number: "12345"} }, []string{`contact "con1": voice:`}},
		{"glue", func(s *Snapshot) {
			s.Hosts = append(s.Hosts, SnapHost{Name: "ns1.b.example", ClID: "reg-a", CrDate: loadNow, Addrs: []netip.Addr{netip.MustParseAddr("192.0.2.9")}})
		}, []string{`host "ns1.b.example": addrs:`}},
		{"two bad", func(s *Snapshot) {
			s.Domains[0].Registrant = "missing"
			s.Contacts[0].Voice = &Phone{Number: "1"}
		}, []string{`registrant: contact "missing"`, `voice:`}},
		{"pendingTransfer status", func(s *Snapshot) { s.Domains[0].Statuses = []string{"pendingTransfer"} }, []string{"pendingTransfer"}},
		{"ok status", func(s *Snapshot) { s.Domains[0].Statuses = []string{"ok"} }, []string{`"ok"`}},
		{"server on contact", func(s *Snapshot) { s.Contacts[0].Statuses = []string{"serverHold"} }, []string{"server statuses are domain-only"}},
		{"server on host", func(s *Snapshot) { s.Hosts[0].Statuses = []string{"serverHold"} }, []string{"server statuses are domain-only"}},
		{"transfer same sponsor", func(s *Snapshot) {
			s.Transfers = []SnapTransfer{{Domain: "a.example", ReID: "reg-a", ReDate: loadNow}}
		}, []string{"transfer"}},
		{"transfer months", func(s *Snapshot) {
			s.Transfers = []SnapTransfer{{Domain: "a.example", ReID: "reg-b", ReDate: loadNow, Months: 6}}
		}, []string{"months"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := baseSnap()
			c.mut(&s)
			r := loadReg(Options{})
			err := r.Load(s)
			require.Error(t, err)
			for _, w := range c.want {
				assert.Contains(t, err.Error(), w)
			}
			assert.Empty(t, r.domains)
			assert.Empty(t, r.contacts)
			assert.Empty(t, r.hosts)
			require.NoError(t, r.CheckInvariants())
		})
	}
}

func TestLoadSingleNameserver(t *testing.T) {
	r := loadReg(Options{})
	require.NoError(t, r.Load(baseSnap()))
	require.NoError(t, r.CheckInvariants())
}

func TestLoadStrictNSWithoutSeed(t *testing.T) {
	r := buildInvariantReg(t)
	d := r.domains["example.com"]
	d.NS = d.NS[:1]
	assert.Error(t, r.CheckInvariants())
}

func TestLoadTransferSeed(t *testing.T) {
	win := time.Hour
	s := baseSnap()
	s.Transfers = []SnapTransfer{{Domain: "a.example", ReID: "reg-b", ReDate: loadNow}}
	r := loadReg(Options{TransferWindow: win})
	require.NoError(t, r.Load(s))
	require.NoError(t, r.CheckInvariants())
	d := r.domains["a.example"]
	assert.Contains(t, d.Statuses, "pendingTransfer")
	assert.Equal(t, TrPending, d.Transfer.Status)
	assert.Equal(t, "reg-a", d.Transfer.AcID)
	assert.Equal(t, 12, d.Transfer.Months)
	assert.Equal(t, loadNow.Add(win), d.Transfer.AcDate)
	assert.Empty(t, r.queues)

	r0 := loadReg(Options{})
	require.NoError(t, r0.Load(s))
	assert.Equal(t, loadNow, r0.domains["a.example"].Transfer.AcDate)
}

func TestLoadTrDate(t *testing.T) {
	s := baseSnap()
	s.Domains[0].TrDate = loadNow.Add(-time.Minute)
	r := loadReg(Options{})
	require.NoError(t, r.Load(s))
	require.NoError(t, r.CheckInvariants())
	rec := r.domains["a.example"].Transfer
	assert.Equal(t, TrClientApproved, rec.Status)
	assert.Equal(t, "reg-a", rec.ReID)
}

func TestLoadMessages(t *testing.T) {
	s := baseSnap()
	s.Messages = []SnapMessage{{ClID: "reg-a", Text: "hi", QDate: loadNow}}
	r := loadReg(Options{MaxQueue: 1})
	require.NoError(t, r.Load(s))
	m, n, ok := r.PollReq("reg-a")
	require.True(t, ok)
	assert.Equal(t, 1, n)
	assert.Equal(t, "hi", m.Text)
	assert.Equal(t, 1, m.ID)

	s.Messages = append(s.Messages, SnapMessage{ClID: "reg-a", Text: "two"})
	r2 := loadReg(Options{MaxQueue: 1})
	err := r2.Load(s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max-queue")
}

func TestLoadMaxObjects(t *testing.T) {
	r := loadReg(Options{MaxObjects: 2})
	err := r.Load(baseSnap())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max-objects")
}

func TestLoadAuthInfo(t *testing.T) {
	s := baseSnap()
	s.Contacts = append(s.Contacts, snapContact("con2"))
	s.Contacts[1].AuthInfo = "s3cret"
	a := loadReg(Options{Seed: 5, Stream: 1})
	b := loadReg(Options{Seed: 5, Stream: 1})
	require.NoError(t, a.Load(s))
	require.NoError(t, b.Load(s))
	assert.Len(t, a.contacts["con1"].AuthInfo, 16)
	assert.Equal(t, "s3cret", a.contacts["con2"].AuthInfo)
	assert.Equal(t, a.contacts["con1"].AuthInfo, b.contacts["con1"].AuthInfo)
	assert.Equal(t, a.domains["a.example"].AuthInfo, b.domains["a.example"].AuthInfo)
}

func TestLoadNonEmpty(t *testing.T) {
	r := loadReg(Options{})
	require.NoError(t, r.Load(baseSnap()))
	assert.Error(t, r.Load(Snapshot{}))
}

func zeroMsgIDs(s Snapshot) Snapshot {
	for i := range s.Messages {
		s.Messages[i].ID = 0
	}
	return s
}

func TestRegistryReset(t *testing.T) {
	s := baseSnap()
	s.Messages = []SnapMessage{{ClID: "reg-a", Text: "hi", QDate: loadNow}}
	o := Options{Clock: simtime.New(loadNow), Seed: 9, Stream: 2}
	r := New(o)
	require.NoError(t, r.Load(s))
	first := r.Snapshot()
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "b.example", Registrant: "con1"})
	require.NoError(t, err)
	require.NoError(t, r.Reset(o, s))
	assert.NotContains(t, r.domains, "b.example")
	assert.Equal(t, first, r.Snapshot())
	require.NoError(t, r.CheckInvariants())
	v, err := r.CreateDomain("reg-a", DomainCreate{Name: "b.example", Registrant: "con1"})
	require.NoError(t, err)
	assert.Equal(t, "2-MOCK", v.ROID)
}

func TestRegistryResetFailureLeavesEmpty(t *testing.T) {
	o := Options{Clock: simtime.New(loadNow)}
	r := New(o)
	require.NoError(t, r.Load(baseSnap()))
	bad := baseSnap()
	bad.Domains[0].Registrant = "nope"
	require.Error(t, r.Reset(o, bad))
	assert.Empty(t, r.domains)
}

func TestSnapshotRoundTrip(t *testing.T) {
	s := baseSnap()
	s.Contacts = append([]SnapContact{snapContact("con0")}, s.Contacts...)
	s.Domains[0].Statuses = []string{"clientHold"}
	s.Domains = append(s.Domains, SnapDomain{Name: "0.example", ClID: "reg-a", CrDate: loadNow, ExDate: loadNow.Add(time.Hour), Registrant: "con0",
		TrDate: loadNow})
	s.Transfers = []SnapTransfer{{Domain: "a.example", ReID: "reg-b", ReDate: loadNow, Months: 24}}
	s.Messages = []SnapMessage{{ClID: "reg-b", Text: "x", QDate: loadNow}, {ClID: "reg-a", Text: "y", QDate: loadNow}}
	o := Options{Seed: 3, Stream: 1, TransferWindow: time.Hour}
	a := loadReg(o)
	require.NoError(t, a.Load(s))
	snap := a.Snapshot()
	assert.Equal(t, "0.example", snap.Domains[0].Name)
	assert.Equal(t, "con0", snap.Contacts[0].ID)
	assert.Equal(t, "reg-a", snap.Messages[0].ClID)
	assert.NotContains(t, snap.Domains[1].Statuses, "pendingTransfer")
	require.Len(t, snap.Transfers, 1)
	b := loadReg(o)
	require.NoError(t, b.Load(snap))
	assert.Equal(t, zeroMsgIDs(snap), zeroMsgIDs(b.Snapshot()))
}

func TestSnapshotNoLazyExpiry(t *testing.T) {
	clk := simtime.New(loadNow)
	o := Options{Clock: clk, TransferWindow: time.Hour}
	r := New(o)
	s := baseSnap()
	s.Transfers = []SnapTransfer{{Domain: "a.example", ReID: "reg-b", ReDate: loadNow}}
	require.NoError(t, r.Load(s))
	clk.Advance(48 * time.Hour)
	snap := r.Snapshot()
	require.Len(t, snap.Transfers, 1)
	assert.Empty(t, snap.Messages)
	assert.Equal(t, "reg-a", snap.Domains[0].ClID)
}

func TestSnapshotConcurrent(t *testing.T) {
	r := loadReg(Options{})
	require.NoError(t, r.Load(baseSnap()))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			_ = r.Snapshot()
		}
	}()
	for i := range 50 {
		_, _ = r.CreateContact("reg-a", ContactCreate{ID: "cc" + string(rune('a'+i%26)) + "x"})
	}
	<-done
}

const dsDigest1 = "49fd46e6c4b45c55d4ac49fd46e6c4b45c55d4ac"

func dsSnap(mut func(d *SnapDomain)) Snapshot {
	s := baseSnap()
	mut(&s.Domains[0])
	return s
}

func pdSnap(g *RGPState) Snapshot {
	return dsSnap(func(d *SnapDomain) {
		d.Statuses = []string{"pendingDelete"}
		d.DeleteAt = loadNow.Add(-3 * day)
		d.RGP = g
	})
}

func TestLoadDS(t *testing.T) {
	ds := DSRecord{KeyTag: 12345, Alg: 3, DigestType: 1, Digest: dsDigest1}
	r := loadReg(Options{})
	require.NoError(t, r.Load(dsSnap(func(d *SnapDomain) { d.DS = []DSRecord{ds}; d.MaxSigLife = 604800 })))
	require.NoError(t, r.CheckInvariants())
	assert.Equal(t, strings.ToUpper(dsDigest1), r.domains["a.example"].DS[0].Digest)
	assert.Equal(t, 604800, r.domains["a.example"].MaxSigLife)

	bad := func(mut func(d *SnapDomain), o Options, want string) {
		t.Helper()
		err := loadReg(o).Load(dsSnap(mut))
		require.Error(t, err)
		assert.Contains(t, err.Error(), want)
	}
	bad(func(d *SnapDomain) { d.DS = []DSRecord{{KeyTag: 70000, Alg: 3, DigestType: 1, Digest: dsDigest1}} }, Options{}, `domain "a.example": dsData`)
	bad(func(d *SnapDomain) { d.DS = []DSRecord{{KeyTag: 1, Alg: 3, DigestType: 1, Digest: "XYZ"}} }, Options{}, "dsData")
	bad(func(d *SnapDomain) { d.DS = []DSRecord{ds, ds} }, Options{}, "duplicate DS record")
	bad(func(d *SnapDomain) { d.MaxSigLife = 604800 }, Options{}, "maxSigLife: needs at least one dsData record")
	bad(func(d *SnapDomain) { d.DS = []DSRecord{ds}; d.MaxSigLife = -1 }, Options{}, "maxSigLife")

	// digest-length policy is not enforced on a seed
	require.NoError(t, loadReg(Options{}).Load(dsSnap(func(d *SnapDomain) {
		d.DS = []DSRecord{{KeyTag: 1, Alg: 3, DigestType: 2, Digest: dsDigest1}}
	})))

	// cap is not enforced on a seed
	over := loadReg(Options{MaxDSRecords: 8})
	require.NoError(t, over.Load(dsSnap(func(d *SnapDomain) {
		for i := 0; i < 9; i++ {
			d.DS = append(d.DS, DSRecord{KeyTag: i, Alg: 3, DigestType: 1, Digest: dsDigest1})
		}
	})))
	assert.True(t, over.relaxedDS)
	require.NoError(t, over.CheckInvariants())
}

func TestLoadRGP(t *testing.T) {
	r := loadReg(Options{RGP: true})
	require.NoError(t, r.Load(pdSnap(&RGPState{Status: RGPRedemptionPeriod})))
	require.NoError(t, r.CheckInvariants())
	assert.Equal(t, RGPRedemptionPeriod, r.domains["a.example"].RGP.Status)

	r = loadReg(Options{RGP: true})
	require.NoError(t, r.Load(pdSnap(nil)))
	assert.Equal(t, RGPRedemptionPeriod, r.domains["a.example"].RGP.Status)

	r = loadReg(Options{RGP: true})
	require.NoError(t, r.Load(pdSnap(&RGPState{Status: RGPPendingRestore})))
	assert.Equal(t, loadNow, r.domains["a.example"].RGP.ResTime)
	r = loadReg(Options{RGP: true})
	require.NoError(t, r.Load(pdSnap(&RGPState{Status: RGPPendingDelete})))
	assert.Equal(t, loadNow, r.domains["a.example"].RGP.PDStart)
	require.NoError(t, r.CheckInvariants())

	bad := func(s Snapshot, o Options, want string) {
		t.Helper()
		err := loadReg(o).Load(s)
		require.Error(t, err)
		assert.Contains(t, err.Error(), want)
	}
	on := Options{RGP: true}
	bad(pdSnap(&RGPState{Status: RGPPendingRestore, ResTime: loadNow.Add(-4 * day)}), on, "rgp: resTime before deleteAt")
	bad(dsSnap(func(d *SnapDomain) { d.RGP = &RGPState{Status: RGPRedemptionPeriod} }), on, "rgp: requires status pendingDelete")
	bad(pdSnap(&RGPState{Status: RGPRedemptionPeriod}), Options{}, "rgp: requires RGP mode (--rgp)")
	bad(pdSnap(&RGPState{Status: "autoRenewPeriod"}), on, "rgp: status must be redemptionPeriod, pendingRestore or pendingDelete")
	bad(pdSnap(&RGPState{Status: RGPRedemptionPeriod, ResTime: loadNow}), on, "resTime is only valid")
	bad(pdSnap(&RGPState{Status: RGPPendingRestore, PDStart: loadNow}), on, "pendingDeleteStart is only valid")
}

func TestSnapshotDSRGPRoundTripAndReset(t *testing.T) {
	o := Options{Clock: simtime.New(loadNow), RGP: true}
	s := baseSnap()
	s.Domains[0].DS = []DSRecord{{KeyTag: 1, Alg: 3, DigestType: 1, Digest: strings.ToUpper(dsDigest1)}}
	s.Domains[0].MaxSigLife = 3600
	for i, g := range []RGPState{
		{Status: RGPRedemptionPeriod},
		{Status: RGPPendingRestore, ResTime: loadNow},
		{Status: RGPPendingDelete, PDStart: loadNow},
	} {
		s.Domains = append(s.Domains, SnapDomain{
			Name: fmt.Sprintf("p%d.example", i), ClID: "reg-a", CrDate: loadNow.Add(-time.Hour),
			ExDate: loadNow.Add(day), Registrant: "con1", Statuses: []string{"pendingDelete"},
			DeleteAt: loadNow.Add(-day), RGP: &g,
		})
	}
	r := New(o)
	require.NoError(t, r.Load(s))
	snap := r.Snapshot()
	r2 := New(o)
	require.NoError(t, r2.Load(snap))
	assert.Equal(t, snap, r2.Snapshot())
	require.NoError(t, r2.CheckInvariants())

	// Reset after a restore request returns to the seeded status.
	_, err := r.RestoreRequest("reg-a", "p0.example")
	require.NoError(t, err)
	assert.Equal(t, RGPPendingRestore, r.domains["p0.example"].RGP.Status)
	require.NoError(t, r.Reset(o, s))
	assert.Equal(t, RGPRedemptionPeriod, r.domains["p0.example"].RGP.Status)
	assert.Equal(t, snap, r.Snapshot())
}
