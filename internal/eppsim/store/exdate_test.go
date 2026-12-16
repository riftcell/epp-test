//go:build unit

package store

import (
	"bytes"
	"log"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exReg builds the xferFixture with the given exDate mode; example.com expires 2027-01-15T10:00:00Z.
func exReg(t *testing.T, mode ExDateMode, o Options) *Registry {
	t.Helper()
	o.ExDateMode = mode
	return xferFixture(t, o)
}

func settle(r *Registry, d time.Duration) {
	r.clock.Advance(d)
	r.Settle()
}

func TestExDateAutoRenewEventTime(t *testing.T) {
	r := exReg(t, ExDateAutoRenew, Options{RGP: true, Grace: true})
	e := r.domains["example.com"].ExDate
	up := r.domains["example.com"].UpID
	settle(r, 366*day) // past E, before E+1y
	d := r.domains["example.com"]
	assert.Equal(t, AddMonths(e, 12), d.ExDate)
	assert.Equal(t, e, d.UpDate)
	assert.Equal(t, up, d.UpID)
	require.Len(t, d.Grace, 1)
	assert.Equal(t, RGPAutoRenewPeriod, d.Grace[0].Kind)
	assert.Equal(t, e.Add(DefaultAutoRenewGrace), d.Grace[0].End)
	require.NoError(t, r.CheckInvariants())

	settle(r, 800*day) // passes E+1y and E+2y
	d = r.domains["example.com"]
	assert.Equal(t, AddMonths(e, 36), d.ExDate)
	assert.Equal(t, AddMonths(e, 24), d.UpDate)
	require.NoError(t, r.CheckInvariants())
}

func TestExDateAutoRenewPendingTransfer(t *testing.T) {
	r := exReg(t, ExDateAutoRenew, Options{})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	settle(r, 366*day)
	d := r.domains["example.com"]
	require.NotNil(t, d.Transfer)
	assert.Equal(t, AddMonths(d.ExDate, 12), d.Transfer.ExDate)
	require.NoError(t, r.CheckInvariants())
}

func TestExDateExpireRGP(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{RGP: true, Grace: true})
	e := r.domains["example.com"].ExDate
	settle(r, 366*day)
	d := r.domains["example.com"]
	require.NotNil(t, d.RGP)
	assert.Equal(t, RGPRedemptionPeriod, d.RGP.Status)
	assert.Equal(t, e, d.DeleteAt)
	assert.Equal(t, e, d.UpDate)
	assert.Contains(t, d.Statuses, "pendingDelete")
	assert.Nil(t, d.Grace)
	require.NoError(t, r.CheckInvariants())
	settle(r, 30*day) // redemption (30d) lapsed -> pendingDelete
	assert.Equal(t, RGPPendingDelete, r.domains["example.com"].RGP.Status)
	settle(r, 10*day)
	assert.NotContains(t, r.domains, "example.com")
	require.NoError(t, r.CheckInvariants())
}

func TestExDateExpireNonRGPDeleteGrace(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{DeleteGrace: 5 * day})
	e := r.domains["example.com"].ExDate
	settle(r, 366*day)
	d := r.domains["example.com"]
	assert.Equal(t, e, d.DeleteAt)
	assert.Contains(t, d.Statuses, "pendingDelete")
	settle(r, 10*day)
	assert.NotContains(t, r.domains, "example.com")
	require.NoError(t, r.CheckInvariants())
}

func TestExDateExpireNoGraceRemoved(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{})
	settle(r, 366*day)
	assert.NotContains(t, r.domains, "example.com")
	// subordinate host ns1.example.com was unreferenced: removed with the parent
	assert.NotContains(t, r.hosts, "ns1.example.com")
	require.NoError(t, r.CheckInvariants())
}

func TestExDateExpireHostPolicy(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{})
	// a second domain references the subordinate host ns1.example.com
	_, err := r.CreateHost("reg-a", HostCreate{Name: "ns2.elsewhere.net"})
	require.NoError(t, err)
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "other.org", Registrant: "regc1", NS: []string{"ns1.example.com", "ns2.elsewhere.net"}})
	require.NoError(t, err)
	r.mu.Lock()
	r.domains["other.org"].ExDate = r.domains["example.com"].ExDate.Add(5 * 365 * day)
	r.mu.Unlock()
	settle(r, 366*day)
	assert.NotContains(t, r.domains, "example.com")
	require.Contains(t, r.hosts, "ns1.example.com")
	assert.Empty(t, r.hosts["ns1.example.com"].Addrs)
	require.NoError(t, r.CheckInvariants())
}

func TestExDateExpireIgnoresProhibitedAndClosesTransfer(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{RGP: true, TransferWindow: 1000 * day})
	r.mu.Lock()
	r.domains["example.com"].Statuses = append(r.domains["example.com"].Statuses, "clientDeleteProhibited")
	r.mu.Unlock()
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	e := r.domains["example.com"].ExDate
	settle(r, 366*day)
	d := r.domains["example.com"]
	require.NotNil(t, d.RGP)
	assert.NotContains(t, d.Statuses, "pendingTransfer")
	assert.Equal(t, TrServerCancelled, d.Transfer.Status)
	assert.Equal(t, e, d.Transfer.AcDate)
	for _, cl := range []string{"reg-a", "reg-b"} {
		assert.Contains(t, texts(r, cl), "Transfer cancelled.")
	}
	require.NoError(t, r.CheckInvariants())
}

func TestExDateOffUntouched(t *testing.T) {
	r := exReg(t, ExDateOff, Options{RGP: true, Grace: true})
	before := r.Snapshot()
	settle(r, 5*366*day)
	r.mu.Lock()
	r.expireLocked(r.clock.Now())
	r.mu.Unlock()
	assert.Equal(t, before.Domains[0].ExDate, r.Snapshot().Domains[0].ExDate)
	assert.Nil(t, r.domains["example.com"].RGP)
}

func TestExDateRestoreRollsForward(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{RGP: true})
	settle(r, 366*day)
	_, err := r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.RestoreReport("reg-a", "example.com")
	require.NoError(t, err)
	r.Settle()
	d := r.domains["example.com"]
	assert.Nil(t, d.RGP)
	assert.True(t, d.ExDate.After(r.clock.Now()))
	require.NoError(t, r.CheckInvariants())
}

func TestExDateLoopGuard(t *testing.T) {
	r := exReg(t, ExDateAutoRenew, Options{})
	r.mu.Lock()
	d := cloneDomain(r.domains["example.com"])
	d.ExDate = r.clock.Now().AddDate(-2000, 0, 0)
	r.domains["example.com"] = d
	r.mu.Unlock()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	r.Settle()
	assert.Equal(t, 1, bytes.Count(buf.Bytes(), []byte("loop guard hit")))
	// 1000 renewals of 12 months from 2000 years back leaves exDate ~1000 years behind
	assert.Equal(t, AddMonths(r.clock.Now().AddDate(-2000, 0, 0), 12*maxAutoRenewChain), r.domains["example.com"].ExDate)
}
