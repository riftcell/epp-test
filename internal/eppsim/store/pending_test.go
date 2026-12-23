//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pendReg(t *testing.T, ops PendingOps, o Options) *Registry {
	t.Helper()
	o.PendingActions = ops
	r := newReg(t, o)
	mustRegistrant(t, r, "regc1")
	return r
}

var trid = TRID{Cl: "cl-1", Sv: "sv-1"}

func TestPendingCreateApproveDeny(t *testing.T) {
	r := pendReg(t, PendingCreate, Options{})
	v, err := r.CreateDomain("reg-a", DomainCreate{Name: "a.com", Registrant: "regc1", TRID: trid})
	require.NoError(t, err)
	assert.True(t, v.Pending)
	assert.Contains(t, v.Statuses, "pendingCreate")
	require.Len(t, r.PendingActions(), 1)
	require.Len(t, r.Snapshot().Pending, 1)
	assert.NotContains(t, r.Snapshot().Domains[0].Statuses, "pendingCreate")

	require.NoError(t, r.ApprovePending("a.com"))
	iv, _, err := r.InfoDomain("reg-a", "a.com", nil, "")
	require.NoError(t, err)
	assert.NotContains(t, iv.Statuses, "pendingCreate")
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	require.NotNil(t, q[0].Pan)
	assert.True(t, q[0].Pan.Result)
	assert.Equal(t, "cl-1", q[0].Pan.ClTRID)
	assert.Equal(t, "sv-1", q[0].Pan.SvTRID)
	assert.Equal(t, "Pending create for domain a.com: approved.", q[0].Text)

	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "b.com", Registrant: "regc1", TRID: trid})
	require.NoError(t, err)
	require.NoError(t, r.DenyPending("b.com"))
	_, _, err = r.InfoDomain("reg-a", "b.com", nil, "")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	assert.NotContains(t, r.domainRefsFor("regc1"), "b.com")
	q = queued(r, "reg-a")
	require.Len(t, q, 2)
	assert.False(t, q[1].Pan.Result)
	assert.Empty(t, r.PendingActions())
}

// domainRefsFor lists domains linked to a registrant (test helper).
func (r *Registry) domainRefsFor(id string) []string {
	var out []string
	for n, d := range r.domains {
		if d.Registrant == id {
			out = append(out, n)
		}
	}
	return out
}

func TestPendingRenew(t *testing.T) {
	r := pendReg(t, PendingRenew, Options{})
	d := mustDomain(t, r, "reg-a", "a.com")
	v, err := r.RenewDomain("reg-a", DomainRenew{Name: "a.com", CurExpDate: d.ExDate.Format("2006-01-02"), Period: "1", TRID: trid})
	require.NoError(t, err)
	assert.True(t, v.Pending)
	assert.Contains(t, v.Statuses, "pendingRenew")
	assert.Equal(t, d.ExDate, v.ExDate)
	require.NoError(t, r.ApprovePending("a.com"))
	iv, _, _ := r.InfoDomain("reg-a", "a.com", nil, "")
	assert.True(t, iv.ExDate.After(d.ExDate))
	assert.NotContains(t, iv.Statuses, "pendingRenew")

	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "a.com", CurExpDate: iv.ExDate.Format("2006-01-02"), Period: "1", TRID: trid})
	require.NoError(t, err)
	require.NoError(t, r.DenyPending("a.com"))
	iv2, _, _ := r.InfoDomain("reg-a", "a.com", nil, "")
	assert.Equal(t, iv.ExDate, iv2.ExDate)
	assert.NotContains(t, iv2.Statuses, "pendingRenew")
}

func TestPendingUpdateAndGate(t *testing.T) {
	r := pendReg(t, PendingUpdate, Options{})
	dv := mustDomain(t, r, "reg-a", "a.com")
	// invalid update is rejected at request time with today's code
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "a.com", Registrant: sp("nope"), TRID: trid})
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	assert.Empty(t, r.PendingActions())

	v, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "a.com", AddStatus: []string{"clientHold"}, TRID: trid})
	require.NoError(t, err)
	assert.True(t, v.Pending)
	assert.Contains(t, v.Statuses, "pendingUpdate")
	assert.NotContains(t, v.Statuses, "clientHold")

	// gate: every transform is 2304, info and check work, second action refused
	for name, call := range map[string]func() error{
		"update": func() error {
			_, e := r.UpdateDomain("reg-a", DomainUpdate{Name: "a.com", AddStatus: []string{"clientRenewProhibited"}})
			return e
		},
		"renew":  func() error { _, e := r.RenewDomain("reg-a", DomainRenew{Name: "a.com", Period: "1"}); return e },
		"delete": func() error { _, e := r.DeleteDomain("reg-a", "a.com"); return e },
		"transfer": func() error {
			_, e := r.TransferRequest("reg-b", DomainTransferReq{Name: "a.com", AuthInfo: sp(dv.AuthInfo)})
			return e
		},
	} {
		err := call()
		require.Error(t, err, name)
		assert.Equal(t, KindProhibited, storeErr(t, err).Kind, name)
	}
	_, _, err = r.InfoDomain("reg-a", "a.com", nil, "")
	require.NoError(t, err)
	assert.Len(t, r.CheckDomains([]string{"a.com"}), 1)

	require.NoError(t, r.ApprovePending("a.com"))
	iv, _, _ := r.InfoDomain("reg-a", "a.com", nil, "")
	assert.Contains(t, iv.Statuses, "clientHold")
	assert.NotContains(t, iv.Statuses, "pendingUpdate")
}

func TestPendingUpdateAppliedWithoutPolicyRecheck(t *testing.T) {
	r := pendReg(t, PendingUpdate, Options{})
	mustDomain(t, r, "reg-a", "a.com")
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "a.com", AddStatus: []string{"clientHold"}, TRID: trid})
	require.NoError(t, err)
	// a registry status that would block updates arrives while pending
	require.NoError(t, r.SetServerStatus("a.com", "serverUpdateProhibited"))
	require.NoError(t, r.ApprovePending("a.com"))
	iv, _, _ := r.InfoDomain("reg-a", "a.com", nil, "")
	assert.Contains(t, iv.Statuses, "clientHold")
}

func TestPendingDenyUpdateDropsChange(t *testing.T) {
	r := pendReg(t, PendingUpdate, Options{})
	mustDomain(t, r, "reg-a", "a.com")
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "a.com", AddStatus: []string{"clientHold"}, TRID: trid})
	require.NoError(t, err)
	require.NoError(t, r.DenyPending("a.com"))
	iv, _, _ := r.InfoDomain("reg-a", "a.com", nil, "")
	assert.NotContains(t, iv.Statuses, "clientHold")
	assert.NotContains(t, iv.Statuses, "pendingUpdate")
}

func TestPendingNothingPending(t *testing.T) {
	r := pendReg(t, PendingAll, Options{})
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "x.com", Registrant: "regc1"})
	require.NoError(t, err)
	require.NoError(t, r.ApprovePending("x.com"))
	for _, f := range []func(string) error{r.ApprovePending, r.DenyPending} {
		err := f("nothing.com")
		assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	}
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "y.com", Registrant: "regc1"})
	require.NoError(t, err)
	require.Len(t, r.Snapshot().Pending, 1)
	require.NoError(t, r.Reset(Options{Clock: r.clock}, Snapshot{}))
	assert.Empty(t, r.PendingActions())
}

func TestPendingPanQueuedWithoutPollEvents(t *testing.T) {
	r := pendReg(t, PendingCreate, Options{PollEvents: 0})
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "a.com", Registrant: "regc1", TRID: TRID{Sv: "sv-9"}})
	require.NoError(t, err)
	require.NoError(t, r.DenyPending("a.com"))
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, "", q[0].Pan.ClTRID)
	assert.Equal(t, "sv-9", q[0].Pan.SvTRID)
	assert.Equal(t, "Pending create for domain a.com: denied.", q[0].Text)
}

func TestPendingTemplate(t *testing.T) {
	r := pendReg(t, PendingCreate, Options{PollTemplates: map[string]string{"pending_action": "{action} {name} {result} {registrar} {date}"}})
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "a.com", Registrant: "regc1", TRID: trid})
	require.NoError(t, err)
	require.NoError(t, r.ApprovePending("a.com"))
	assert.Equal(t, "create a.com approved reg-a 2026-01-15", queued(r, "reg-a")[0].Text)
}
