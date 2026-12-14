//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransferImmediate(t *testing.T) {
	r := xferFixture(t, Options{TransferImmediate: true})
	now := r.clock.Now()
	v0 := infoClID(t, r, "example.com")

	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	assert.Equal(t, TrServerApproved, v.Status)
	assert.Equal(t, "reg-b", v.ReID)
	assert.Equal(t, "reg-a", v.AcID)
	assert.Equal(t, now, v.ReDate)
	assert.Equal(t, now, v.AcDate)

	iv, _, err := r.InfoDomain("reg-b", "example.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, "reg-b", iv.ClID)
	assert.Equal(t, AddMonths(v0.ExDate, 12), iv.ExDate)
	assert.NotContains(t, iv.Statuses, "pendingTransfer")
	assert.NotEqual(t, "pw-ex", r.domains["example.com"].AuthInfo)

	for _, cl := range []string{"reg-a", "reg-b"} {
		assert.Equal(t, []string{MsgTransferAutoApproved}, texts(r, cl), cl)
	}
	require.NoError(t, r.CheckInvariants())
}

func TestTransferImmediateErrors(t *testing.T) {
	r := xferFixture(t, Options{TransferImmediate: true})
	_, err := xreq(r, "reg-b", "bad", "", "")
	assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind)
	_, err = xreq(r, "reg-b", "", "", "")
	assert.Equal(t, KindMissing, storeErr(t, err).Kind)
	_, err = xreq(r, "reg-a", "pw-ex", "", "")
	assert.Equal(t, KindNotEligible, storeErr(t, err).Kind)
}

func TestAuthInfoTTL(t *testing.T) {
	const ttl = 960 * time.Hour
	r := xferFixture(t, Options{AuthInfoTTL: ttl, AuthInfoTTLReason: "[eurid.authinfo.ttl] x"})
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "other.com", Registrant: "regc1", AuthInfo: "pw-ot", Period: "5", PeriodUnit: "y"})
	require.NoError(t, err)

	r.clock.Advance(ttl - time.Second)
	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	assert.Equal(t, TrPending, v.Status)

	r.clock.Advance(time.Second)
	pw := "pw-ot"
	_, err = r.TransferRequest("reg-b", DomainTransferReq{Name: "other.com", AuthInfo: &pw})
	e := storeErr(t, err)
	assert.Equal(t, KindAuthInfo, e.Kind)
	assert.Equal(t, "[eurid.authinfo.ttl] x", e.Reason)
	assert.Equal(t, "domain:authInfo", e.Value)

	// Expiry only matters once the authInfo matched.
	bad := "wrong"
	_, err = r.TransferRequest("reg-b", DomainTransferReq{Name: "other.com", AuthInfo: &bad})
	e = storeErr(t, err)
	assert.Equal(t, KindAuthInfo, e.Kind)
	assert.Equal(t, "invalid authorization information", e.Reason)
}

func TestAuthInfoTTLDefaultReason(t *testing.T) {
	r := xferFixture(t, Options{AuthInfoTTL: time.Hour})
	r.clock.Advance(time.Hour)
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	assert.Equal(t, "authorization information has expired", storeErr(t, err).Reason)
}

func TestAuthInfoTTLResetByUpdate(t *testing.T) {
	const ttl = 960 * time.Hour
	r := xferFixture(t, Options{AuthInfoTTL: ttl})
	r.clock.Advance(900 * time.Hour)
	pw := "new-pw"
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AuthInfo: &pw})
	require.NoError(t, err)
	r.clock.Advance(60 * time.Hour)
	v, err := xreq(r, "reg-b", pw, "", "")
	require.NoError(t, err)
	assert.Equal(t, TrPending, v.Status)
}

func TestAuthInfoAtOnTransferAndLoad(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.clock.Advance(time.Hour)
	_, err = r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, r.clock.Now(), r.domains["example.com"].AuthInfoAt)

	r2 := loadReg(Options{})
	require.NoError(t, r2.Load(baseSnap()))
	assert.Equal(t, r2.clock.Now(), r2.domains["a.example"].AuthInfoAt)
}

func vrep() *VerificationReport {
	return &VerificationReport{Result: "success", VerificationDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Method: "m"}
}

func TestContactVerificationCreate(t *testing.T) {
	r := newReg(t, Options{})
	in := goodContact("abc")
	in.Verification = vrep()
	c, err := r.CreateContact("reg-a", in)
	require.NoError(t, err)
	require.NotNil(t, c.Verification)
	assert.Equal(t, "success", c.Verification.Result)
	assert.Equal(t, "m", c.Verification.Method)
	assert.Equal(t, r.clock.Now(), c.Verification.ReceivedDate)
	assert.Equal(t, "reg-a", c.Verification.ClID)

	// no aliasing of the input or of returned copies
	in.Verification.Result = "failure"
	c.Verification.Result = "failure"
	got, _, err := r.InfoContact("reg-a", "abc", nil)
	require.NoError(t, err)
	assert.Equal(t, "success", got.Verification.Result)

	_, err = r.CreateContact("reg-a", goodContact("def"))
	require.NoError(t, err)
	got, _, err = r.InfoContact("reg-a", "def", nil)
	require.NoError(t, err)
	assert.Nil(t, got.Verification)
}

func TestContactVerificationUpdate(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("abc"))
	require.NoError(t, err)
	r.clock.Advance(time.Minute)

	c, err := r.UpdateContact("reg-a", ContactUpdate{ID: "abc", Verification: vrep()})
	require.NoError(t, err)
	require.NotNil(t, c.Verification)
	assert.Equal(t, r.clock.Now(), c.UpDate)
	assert.Equal(t, "reg-a", c.UpID)

	rep := vrep()
	rep.Result = "failure"
	c, err = r.UpdateContact("reg-a", ContactUpdate{ID: "abc", Chg: &ContactChange{}, Verification: rep})
	require.NoError(t, err)
	assert.Equal(t, "failure", c.Verification.Result)

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "abc"})
	e := storeErr(t, err)
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "update needs at least one of add, rem or chg", e.Reason)
}

func TestContactVerificationProhibited(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("abc"))
	require.NoError(t, err)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "abc", AddStatus: []string{"clientUpdateProhibited"}})
	require.NoError(t, err)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "abc", Verification: vrep()})
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
}
