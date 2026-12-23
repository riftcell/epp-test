//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dur(d time.Duration) CaseDeadline { return CaseDeadline{After: d} }

func caseReg(t *testing.T, o Options) *Registry {
	t.Helper()
	r := xferFixture(t, o)
	require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
	return r
}

func TestCaseHoldAndDelete(t *testing.T) {
	r := caseReg(t, Options{})
	c, err := r.OpenCase("example.com", dur(10*day), dur(5*day))
	require.NoError(t, err)
	assert.Equal(t, c.Opened.Add(10*day), c.Deactivate)
	assert.Equal(t, c.Deactivate.Add(5*day), c.Delete)
	settle(r, 9*day)
	assert.NotContains(t, r.domains["example.com"].Statuses, "serverHold")
	settle(r, day)
	d := r.domains["example.com"]
	assert.Contains(t, d.Statuses, "serverHold")
	assert.True(t, d.Case.Held)
	assert.True(t, d.Case.HoldAdded)
	require.NoError(t, r.CheckInvariants())
	settle(r, 5*day)
	assert.NotContains(t, r.domains, "example.com")
}

func TestCaseDeleteBypassesProhibition(t *testing.T) {
	r := caseReg(t, Options{})
	require.NoError(t, r.SetServerStatus("example.com", "serverDeleteProhibited"))
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	settle(r, 3*day)
	assert.NotContains(t, r.domains, "example.com")
}

func TestCaseDeleteIntoQuarantine(t *testing.T) {
	r := caseReg(t, Options{Quarantine: 30 * day, PollEvents: PollAll})
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	settle(r, 2*day)
	d := r.domains["example.com"]
	require.NotNil(t, d)
	require.NotNil(t, d.Quarantine)
	assert.Nil(t, d.Case)
	require.NoError(t, r.CheckInvariants())
}

func TestCaseJumpEqualsSteps(t *testing.T) {
	mk := func() *Registry {
		r := caseReg(t, Options{PollEvents: PollAll})
		_, err := r.OpenCase("example.com", dur(3*day), dur(4*day))
		require.NoError(t, err)
		return r
	}
	a := mk()
	settle(a, 20*day)
	b := mk()
	for range 20 {
		settle(b, day)
	}
	assert.Equal(t, a.Snapshot(), b.Snapshot())
	assert.NotContains(t, a.domains, "example.com")
}

func TestCaseAbsoluteDeadlines(t *testing.T) {
	r := caseReg(t, Options{})
	now := r.clock.Now()
	c, err := r.OpenCase("example.com", CaseDeadline{At: now.Add(2 * day)}, CaseDeadline{At: now.Add(4 * day)})
	require.NoError(t, err)
	assert.Equal(t, now.Add(4*day), c.Delete)
	r2 := caseReg(t, Options{})
	_, err = r2.OpenCase("example.com", CaseDeadline{At: now.Add(4 * day)}, CaseDeadline{At: now.Add(2 * day)})
	assert.Equal(t, KindSyntax, lockKind(t, err))
	_, err = r2.OpenCase("example.com", CaseDeadline{At: now.Add(-day)}, CaseDeadline{At: now.Add(2 * day)})
	assert.Equal(t, KindSyntax, lockKind(t, err))
}

func TestCaseSecondOpenRefused(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	_, err = r.OpenCase("example.com", dur(day), dur(day))
	assert.Equal(t, KindPolicy, lockKind(t, err))
	require.NoError(t, r.ReportCase("example.com"))
	_, err = r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	assert.Equal(t, KindNotFound, lockKind(t, r.ReportCase("nope.example")))
	settle(r, 5*day)
	assert.Equal(t, KindNotFound, lockKind(t, r.ReportCase("example.com")))
}

func TestCaseDefaults(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", CaseDeadline{}, CaseDeadline{})
	assert.Equal(t, KindMissing, lockKind(t, err))
	_, err = r.OpenCase("example.com", dur(day), CaseDeadline{})
	assert.Equal(t, KindMissing, lockKind(t, err))
	r2 := caseReg(t, Options{CaseDefaults: CaseDefaults{Deactivate: 21 * day, DeleteAfterHold: 30 * day}})
	c, err := r2.OpenCase("example.com", CaseDeadline{}, CaseDeadline{})
	require.NoError(t, err)
	assert.Equal(t, c.Opened.Add(21*day), c.Deactivate)
	assert.Equal(t, c.Opened.Add(51*day), c.Delete)
}

func TestCaseExistingHoldNotOwned(t *testing.T) {
	r := caseReg(t, Options{})
	require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
	_, err := r.OpenCase("example.com", dur(day), dur(5*day))
	require.NoError(t, err)
	settle(r, 2*day)
	c := r.domains["example.com"].Case
	assert.True(t, c.Held)
	assert.False(t, c.HoldAdded)
	require.NoError(t, r.ReportCase("example.com"))
	assert.Contains(t, r.domains["example.com"].Statuses, "serverHold")
}

func TestCaseOpenRefusals(t *testing.T) {
	r := caseReg(t, Options{DeleteGrace: 5 * day})
	_, err := r.OpenCase("nope.example", dur(day), dur(day))
	assert.Equal(t, KindNotFound, lockKind(t, err))
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.OpenCase("example.com", dur(day), dur(day))
	assert.Equal(t, KindProhibited, lockKind(t, err))
}

func TestCaseCloseOwnership(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(day), dur(5*day))
	require.NoError(t, err)
	settle(r, 2*day)
	require.NoError(t, r.ReportCase("example.com"))
	d := r.domains["example.com"]
	assert.Nil(t, d.Case)
	assert.NotContains(t, d.Statuses, "serverHold")
	// closing before the hold cancels the delete
	r2 := caseReg(t, Options{})
	_, err = r2.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	require.NoError(t, r2.ReportCase("example.com"))
	settle(r2, 10*day)
	assert.Contains(t, r2.domains, "example.com")
}

func TestCaseSuspendInterplay(t *testing.T) {
	r := caseReg(t, Options{})
	require.NoError(t, r.SuspendDomain("example.com"))
	_, err := r.OpenCase("example.com", dur(day), dur(9*day))
	require.NoError(t, err)
	settle(r, 2*day)
	assert.False(t, r.domains["example.com"].Case.HoldAdded)
	require.NoError(t, r.ReinstateDomain("example.com"))
	d := r.domains["example.com"]
	assert.Contains(t, d.Statuses, "serverHold")
	assert.True(t, d.Case.HoldAdded)
	require.NoError(t, r.CheckInvariants())
	assert.Equal(t, KindPolicy, lockKind(t, r.ClearServerStatus("example.com", "serverHold")))
	require.NoError(t, r.ReportCase("example.com"))
	assert.NotContains(t, r.domains["example.com"].Statuses, "serverHold")

	r2 := caseReg(t, Options{})
	_, err = r2.OpenCase("example.com", dur(day), dur(9*day))
	require.NoError(t, err)
	settle(r2, 2*day)
	require.NoError(t, r2.SuspendDomain("example.com"))
	assert.False(t, r2.domains["example.com"].HoldAdded)
	require.NoError(t, r2.ReinstateDomain("example.com"))
	assert.Contains(t, r2.domains["example.com"].Statuses, "serverHold")
}

func TestCaseDroppedOnPendingDelete(t *testing.T) {
	cases := map[string]Options{
		"delete grace": {DeleteGrace: 5 * day},
		"rgp":          {RGP: true, DeleteGrace: 5 * day},
		"quarantine":   {Quarantine: 5 * day},
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			r := caseReg(t, o)
			_, err := r.OpenCase("example.com", dur(10*day), dur(10*day))
			require.NoError(t, err)
			_, err = r.DeleteDomain("reg-a", "example.com")
			require.NoError(t, err)
			assert.Nil(t, r.domains["example.com"].Case)
			require.NoError(t, r.CheckInvariants())
			settle(r, 15*day)
			require.NoError(t, r.CheckInvariants())
		})
	}
	t.Run("expiry", func(t *testing.T) {
		r := exReg(t, ExDateExpire, Options{DeleteGrace: 5 * day})
		_, err := r.OpenCase("example.com", dur(1000*day), dur(day))
		require.NoError(t, err)
		settle(r, 400*day)
		if d := r.domains["example.com"]; d != nil {
			assert.Nil(t, d.Case)
		}
		require.NoError(t, r.CheckInvariants())
	})
	t.Run("scheduled delete", func(t *testing.T) {
		r := caseReg(t, Options{ScheduledDelete: true, Quarantine: 5 * day})
		at := r.clock.Now().Add(3 * day)
		_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{Schedule: &at})
		require.NoError(t, err)
		_, err = r.OpenCase("example.com", dur(20*day), dur(day))
		require.NoError(t, err)
		settle(r, 4*day)
		assert.Nil(t, r.domains["example.com"].Case)
		require.NoError(t, r.CheckInvariants())
	})
}

func TestCaseInvariantOrder(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(2*day), dur(day))
	require.NoError(t, err)
	d := cloneDomain(r.domains["example.com"])
	d.Case.Delete = d.Case.Deactivate
	r.domains["example.com"] = d
	assert.Error(t, r.CheckInvariants())
}

func TestCaseResetDrops(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	opts := r.opts
	require.NoError(t, r.Reset(opts, Snapshot{}))
	assert.Empty(t, r.domains)
}
