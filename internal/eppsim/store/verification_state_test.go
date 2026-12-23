//go:build unit

package store

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCaseViews(t *testing.T) {
	r := caseReg(t, Options{})
	v, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	assert.Nil(t, v.Case)
	c, _, err := r.InfoContact("reg-a", "regc1", nil)
	require.NoError(t, err)
	assert.Nil(t, c.Case)

	oc, err := r.OpenCase("example.com", dur(10*day), dur(5*day))
	require.NoError(t, err)
	v, _, _ = r.InfoDomain("reg-a", "example.com", nil, "")
	require.NotNil(t, v.Case)
	assert.False(t, v.Case.Held)
	assert.True(t, v.Case.ActionDate.Equal(oc.Deactivate))
	c, _, _ = r.InfoContact("reg-a", "regc1", nil)
	require.NotNil(t, c.Case)
	assert.True(t, c.Case.ActionDate.Equal(oc.Deactivate))

	settle(r, 10*day)
	v, _, _ = r.InfoDomain("reg-a", "example.com", nil, "")
	assert.True(t, v.Case.Held)
	assert.True(t, v.Case.ActionDate.Equal(oc.Delete))

	// a second, later case: earliest action date wins, held if any is held
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "other.com", Registrant: "regc1", AuthInfo: "pw"})
	require.NoError(t, err)
	oc2, err := r.OpenCase("other.com", dur(20*day), dur(5*day))
	require.NoError(t, err)
	c, _, _ = r.InfoContact("reg-a", "regc1", nil)
	assert.True(t, c.Case.Held)
	assert.True(t, c.Case.ActionDate.Equal(oc.Delete))
	assert.True(t, oc2.Deactivate.After(oc.Delete))

	snap := r.Snapshot()
	b, err := json.Marshal(snap.Contacts)
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"Case"`)
	require.NoError(t, r.CheckInvariants())
}

func TestCaseSnapshotRoundTrip(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(day), dur(5*day))
	require.NoError(t, err)
	settle(r, day)
	snap := r.Snapshot()
	require.NotNil(t, snap.Domains[0].Case)
	assert.True(t, snap.Domains[0].Case.Held)
	assert.True(t, snap.Domains[0].Case.HoldAdded)

	r2 := newReg(t, Options{})
	require.NoError(t, r2.Load(snap))
	assert.Equal(t, snap, r2.Snapshot())
	settle(r2, 7*day)
	assert.NotContains(t, r2.domains, "example.com")
}

func TestCaseLoadValidation(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(day), dur(5*day))
	require.NoError(t, err)
	snap := r.Snapshot()

	bad := snap
	bad.Domains = append([]SnapDomain(nil), snap.Domains...)
	c := *snap.Domains[0].Case
	c.Delete = c.Deactivate
	bad.Domains[0].Case = &c
	assert.ErrorContains(t, newReg(t, Options{}).Load(bad), "deletion must be after")

	c2 := *snap.Domains[0].Case
	c2.HoldAdded = true
	bad.Domains[0].Case = &c2
	assert.ErrorContains(t, newReg(t, Options{}).Load(bad), "hold_added requires held")
}
