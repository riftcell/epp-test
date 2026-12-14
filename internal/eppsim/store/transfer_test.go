//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// xferFixture: reg-a owns example.com (authInfo pw-ex) with subordinate host ns1.example.com.
func xferFixture(t *testing.T, o Options) *Registry {
	t.Helper()
	r := newReg(t, o)
	mustRegistrant(t, r, "regc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", AuthInfo: "pw-ex"})
	require.NoError(t, err)
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{{IP: "v4", Value: "192.0.2.1"}}})
	require.NoError(t, err)
	return r
}

func xreq(r *Registry, clID, pw, period, unit string) (TransferView, error) {
	return r.TransferRequest(clID, DomainTransferReq{Name: "example.com", AuthInfo: &pw, Period: period, PeriodUnit: unit})
}

func texts(r *Registry, clID string) []string {
	var out []string
	for {
		m, _, ok := r.PollReq(clID)
		if !ok {
			return out
		}
		out = append(out, m.Text)
		if _, err := r.PollAck(clID, m.MsgID()); err != nil {
			return out
		}
	}
}

func TestTransferRequest(t *testing.T) {
	r := xferFixture(t, Options{})
	old := ts(t, "2027-01-15T10:00:00Z")
	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	assert.Equal(t, TrPending, v.Status)
	assert.Equal(t, "reg-b", v.ReID)
	assert.Equal(t, "reg-a", v.AcID)
	assert.Equal(t, r.clock.Now(), v.ReDate)
	assert.Equal(t, v.ReDate, v.AcDate)
	assert.Equal(t, AddMonths(old, 12), v.ExDate)
	iv, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	assert.Contains(t, iv.Statuses, "pendingTransfer")
	assert.NotContains(t, iv.Statuses, "ok")

	cases := []struct {
		name string
		call func() error
		kind Kind
		val  string
	}{
		{"own", func() error { _, e := xreq(r, "reg-a", "pw-ex", "", ""); return e }, KindNotEligible, ""},
		{"wrong pw", func() error { _, e := xreq(r, "reg-c", "bad", "", ""); return e }, KindAuthInfo, "domain:authInfo"},
		{"empty pw", func() error { _, e := xreq(r, "reg-c", "", "", ""); return e }, KindMissing, "domain:authInfo"},
		{"nil pw", func() error {
			_, e := r.TransferRequest("reg-c", DomainTransferReq{Name: "example.com"})
			return e
		}, KindMissing, "domain:authInfo"},
		{"unknown", func() error {
			pw := "x"
			_, e := r.TransferRequest("reg-c", DomainTransferReq{Name: "no.com", AuthInfo: &pw})
			return e
		}, KindNotFound, ""},
		{"pending", func() error { _, e := xreq(r, "reg-c", "pw-ex", "", ""); return e }, KindPendingTransfer, ""},
	}
	for _, c := range cases {
		e := storeErr(t, c.call())
		assert.Equal(t, c.kind, e.Kind, c.name)
		if c.val != "" {
			assert.Equal(t, c.val, e.Value, c.name)
		}
	}
}

func TestTransferRequestProhibitedAndPeriod(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientTransferProhibited"}})
	require.NoError(t, err)
	e := storeErr(t, errOf(xreq(r, "reg-b", "pw-ex", "", "")))
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "clientTransferProhibited", e.Value)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", RemStatus: []string{"clientTransferProhibited"}})
	require.NoError(t, err)
	require.NoError(t, r.SetServerStatus("example.com", "serverTransferProhibited"))
	e = storeErr(t, errOf(xreq(r, "reg-b", "pw-ex", "", "")))
	assert.Equal(t, "serverTransferProhibited", e.Value)

	r2 := newReg(t, Options{DeleteGrace: 3600e9})
	mustDomain(t, r2, "reg-a", "example.com")
	_, err = r2.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	pw := "x"
	_, err = r2.TransferRequest("reg-b", DomainTransferReq{Name: "example.com", AuthInfo: &pw})
	assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind) // wrong pw is reported before status

	r3 := xferFixture(t, Options{})
	for _, p := range [][2]string{{"11", "y"}, {"6", "m"}} {
		e := storeErr(t, errOf(xreq(r3, "reg-b", "pw-ex", p[0], p[1])))
		assert.Equal(t, KindPolicy, e.Kind)
		assert.Equal(t, "domain:period", e.Value)
	}
	r4 := newReg(t, Options{})
	mustRegistrant(t, r4, "regc1")
	_, err = r4.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", AuthInfo: "pw-ex", Period: "9", PeriodUnit: "y"})
	require.NoError(t, err)
	e = storeErr(t, errOf(xreq(r4, "reg-b", "pw-ex", "2", "y")))
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "domain:period", e.Value)
}

func TestTransferRequestPendingDelete(t *testing.T) {
	r := newReg(t, Options{DeleteGrace: 3600e9})
	mustRegistrant(t, r, "regc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", AuthInfo: "pw-ex"})
	require.NoError(t, err)
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	e := storeErr(t, errOf(xreq(r, "reg-b", "pw-ex", "", "")))
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "pendingDelete", e.Value)
}

func errOf(_ TransferView, err error) error { return err }

func TestTransferRequestWindowAcDate(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: 15e9})
	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	assert.Equal(t, v.ReDate.Add(15e9), v.AcDate)
	assert.Equal(t, v.AcDate, r.nextTransfer)
}

func TestTransferPendingBlocks(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	assert.Equal(t, "pendingTransfer", storeErr(t, err).Value)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: "2027-01-15"})
	assert.Equal(t, "pendingTransfer", storeErr(t, err).Value)
	_, err = r.DeleteDomain("reg-a", "example.com")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = r.UpdateDomain("reg-b", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	assert.NoError(t, err)
}

func TestTransferPartyChecks(t *testing.T) {
	r := xferFixture(t, Options{})
	for _, f := range []func() (TransferView, error){
		func() (TransferView, error) { return r.TransferApprove("reg-a", "example.com") },
		func() (TransferView, error) { return r.TransferReject("reg-a", "example.com") },
		func() (TransferView, error) { return r.TransferCancel("reg-b", "example.com") },
	} {
		assert.Equal(t, KindNotPending, storeErr(t, errOf(f())).Kind)
	}
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	assert.Equal(t, KindNotSponsor, storeErr(t, errOf(r.TransferApprove("reg-b", "example.com"))).Kind)
	assert.Equal(t, KindNotSponsor, storeErr(t, errOf(r.TransferApprove("reg-c", "example.com"))).Kind)
	assert.Equal(t, KindNotSponsor, storeErr(t, errOf(r.TransferReject("reg-b", "example.com"))).Kind)
	assert.Equal(t, KindNotSponsor, storeErr(t, errOf(r.TransferCancel("reg-a", "example.com"))).Kind)
}

func TestTransferApprove(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	require.NoError(t, err)
	_, err = xreq(r, "reg-b", "pw-ex", "2", "y")
	require.NoError(t, err)
	v, err := r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrClientApproved, v.Status)

	iv, _, err := r.InfoDomain("reg-b", "example.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, "reg-b", iv.ClID)
	assert.Equal(t, r.clock.Now(), iv.TrDate)
	assert.Equal(t, ts(t, "2029-01-15T10:00:00Z"), iv.ExDate)
	assert.NotEmpty(t, iv.AuthInfo)
	assert.NotEqual(t, "pw-ex", iv.AuthInfo)
	assert.Contains(t, iv.Statuses, "clientHold")
	assert.NotContains(t, iv.Statuses, "pendingTransfer")
	pw := "pw-ex"
	_, _, err = r.InfoDomain("reg-a", "example.com", &pw, "")
	assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind)
	h, err := r.InfoHost("ns1.example.com")
	require.NoError(t, err)
	assert.Equal(t, "reg-b", h.ClID)
	c, _, err := r.InfoContact("reg-a", "regc1", nil)
	require.NoError(t, err)
	assert.Equal(t, "reg-a", c.ClID)
	q, err := r.TransferQuery("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrClientApproved, q.Status)
	assert.Equal(t, r.clock.Now(), q.AcDate)

	want := []string{MsgTransferRequested, MsgTransferApproved}
	assert.Equal(t, want, texts(r, "reg-a"))
	assert.Equal(t, want, texts(r, "reg-b"))

	// transfer back with the new authInfo
	back, err := xreq(r, "reg-a", iv.AuthInfo, "", "")
	require.NoError(t, err)
	assert.Equal(t, "reg-a", back.ReID)
}

func TestTransferRejectCancel(t *testing.T) {
	r := xferFixture(t, Options{})
	before, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	_, err = xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	v, err := r.TransferReject("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrClientRejected, v.Status)
	after, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, before.ClID, after.ClID)
	assert.Equal(t, before.ExDate, after.ExDate)
	assert.Equal(t, before.AuthInfo, after.AuthInfo)
	assert.NotContains(t, after.Statuses, "pendingTransfer")
	assert.Equal(t, []string{MsgTransferRequested, MsgTransferRejected}, texts(r, "reg-a"))
	assert.Equal(t, []string{MsgTransferRequested, MsgTransferRejected}, texts(r, "reg-b"))

	// repeat request overwrites the record, then cancel
	_, err = xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	v, err = r.TransferCancel("reg-b", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrClientCancelled, v.Status)
	assert.Equal(t, []string{MsgTransferRequested, MsgTransferCancelled}, texts(r, "reg-a"))
}

func TestTransferQuery(t *testing.T) {
	r := xferFixture(t, Options{})
	assert.Equal(t, KindNotPending, storeErr(t, errOf(r.TransferQuery("reg-a", "example.com"))).Kind)
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	for _, id := range []string{"reg-a", "reg-b"} {
		v, err := r.TransferQuery(id, "example.com")
		require.NoError(t, err)
		assert.Equal(t, TrPending, v.Status)
	}
	assert.Equal(t, KindNotSponsor, storeErr(t, errOf(r.TransferQuery("reg-c", "example.com"))).Kind)
	_, err = r.TransferReject("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, KindNotSponsor, storeErr(t, errOf(r.TransferQuery("reg-c", "example.com"))).Kind)
}

func TestTransferMessages(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	ma, _, ok := r.PollReq("reg-a")
	require.True(t, ok)
	mb, _, ok := r.PollReq("reg-b")
	require.True(t, ok)
	assert.Equal(t, MsgTransferRequested, ma.Text)
	assert.Equal(t, MsgTransferRequested, mb.Text)
	require.NotNil(t, ma.Transfer)
	assert.Equal(t, TrPending, ma.Transfer.Status)
	assert.Less(t, ma.ID, mb.ID)
}

func TestTransferAuthInfoDeterministic(t *testing.T) {
	run := func() string {
		r := xferFixture(t, Options{Seed: 5, Stream: 3})
		_, err := xreq(r, "reg-b", "pw-ex", "", "")
		require.NoError(t, err)
		_, err = r.TransferApprove("reg-a", "example.com")
		require.NoError(t, err)
		iv, _, err := r.InfoDomain("reg-b", "example.com", nil, "")
		require.NoError(t, err)
		return iv.AuthInfo
	}
	assert.Equal(t, run(), run())
}
