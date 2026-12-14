//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

const autoWin = 15 * time.Second

func infoClID(t *testing.T, r *Registry, name string) DomainView {
	t.Helper()
	v, _, err := r.InfoDomain("reg-a", name, nil, "")
	require.NoError(t, err)
	return v
}

func TestAutoApprove(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: autoWin})
	v0 := infoClID(t, r, "example.com")
	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	T := v.ReDate
	r.clock.Advance(14 * time.Second)
	iv := infoClID(t, r, "example.com")
	assert.Equal(t, "reg-a", iv.ClID)
	assert.Contains(t, iv.Statuses, "pendingTransfer")
	r.clock.Advance(time.Second)
	iv = infoClID(t, r, "example.com")
	assert.Equal(t, "reg-b", iv.ClID)
	assert.Equal(t, T.Add(autoWin), iv.TrDate)
	q, err := r.TransferQuery("reg-b", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrServerApproved, q.Status)
	assert.Equal(t, T.Add(autoWin), q.AcDate)
	assert.Equal(t, AddMonths(v0.ExDate, 12), q.ExDate)
}

func TestAutoApproveLargeJump(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: autoWin})
	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	T := v.ReDate
	r.clock.Advance(10 * time.Hour)
	iv := infoClID(t, r, "example.com")
	assert.Equal(t, T.Add(autoWin), iv.TrDate)
	q, err := r.TransferQuery("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, TrServerApproved, q.Status)
	assert.Equal(t, T.Add(autoWin), q.AcDate)
	for _, cl := range []string{"reg-a", "reg-b"} {
		var found bool
		for {
			m, _, ok := r.PollReq(cl)
			if !ok {
				break
			}
			if m.Text == MsgTransferAutoApproved {
				found = true
				assert.Equal(t, T.Add(autoWin), m.QDate)
				require.NotNil(t, m.Transfer)
				assert.Equal(t, TrServerApproved, m.Transfer.Status)
			}
			_, err := r.PollAck(cl, m.MsgID())
			require.NoError(t, err)
		}
		assert.True(t, found, cl)
	}
}

func TestAutoApproveViaPoll(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: autoWin})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.clock.Advance(autoWin)
	m, n, ok := r.PollReq("reg-a")
	require.True(t, ok)
	assert.Equal(t, 2, n)
	assert.Equal(t, MsgTransferRequested, m.Text)
}

func TestAutoApproveDisabled(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.clock.Advance(1000 * time.Hour)
	iv := infoClID(t, r, "example.com")
	assert.Equal(t, "reg-a", iv.ClID)
	assert.Contains(t, iv.Statuses, "pendingTransfer")
	r.mu.RLock()
	defer r.mu.RUnlock()
	assert.True(t, r.nextTransfer.IsZero())
}

func twoDomains(t *testing.T, o Options) *Registry {
	t.Helper()
	r := newReg(t, o)
	mustRegistrant(t, r, "regc1")
	for _, n := range []string{"b.example", "a.example", "x.example", "y.example"} {
		_, err := r.CreateDomain("reg-a", DomainCreate{Name: n, Registrant: "regc1", AuthInfo: "pw-" + n})
		require.NoError(t, err)
	}
	return r
}

func reqName(t *testing.T, r *Registry, n string) {
	t.Helper()
	pw := "pw-" + n
	_, err := r.TransferRequest("reg-b", DomainTransferReq{Name: n, AuthInfo: &pw})
	require.NoError(t, err)
}

func autoIDs(r *Registry, cl string) map[string]int {
	out := map[string]int{}
	for {
		m, _, ok := r.PollReq(cl)
		if !ok {
			return out
		}
		if m.Text == MsgTransferAutoApproved {
			out[m.Transfer.Name] = m.ID
		}
		if _, err := r.PollAck(cl, m.MsgID()); err != nil {
			return out
		}
	}
}

func TestAutoApproveOrder(t *testing.T) {
	run := func() (*Registry, map[string]int) {
		r := twoDomains(t, Options{TransferWindow: autoWin, Seed: 3})
		reqName(t, r, "b.example")
		reqName(t, r, "a.example")
		r.clock.Advance(autoWin)
		_, _, _ = r.PollReq("reg-a") // triggers expiry
		return r, autoIDs(r, "reg-b")
	}
	r1, ids := run()
	assert.Less(t, ids["a.example"], ids["b.example"])
	r2, _ := run()
	for _, n := range []string{"a.example", "b.example"} {
		r1.mu.RLock()
		a1 := r1.domains[n].AuthInfo
		r1.mu.RUnlock()
		r2.mu.RLock()
		a2 := r2.domains[n].AuthInfo
		r2.mu.RUnlock()
		assert.Equal(t, a1, a2, n)
		assert.NotEqual(t, "pw-"+n, a1)
	}
}

func TestAutoApproveStaggered(t *testing.T) {
	r := twoDomains(t, Options{TransferWindow: autoWin})
	reqName(t, r, "x.example")
	r.clock.Advance(5 * time.Second)
	reqName(t, r, "y.example")
	r.clock.Advance(11 * time.Second)
	assert.Equal(t, "reg-b", infoClID(t, r, "x.example").ClID)
	assert.Equal(t, "reg-a", infoClID(t, r, "y.example").ClID)
	r.clock.Advance(4 * time.Second)
	assert.Equal(t, "reg-b", infoClID(t, r, "y.example").ClID)
}

func TestAutoApproveRunningClock(t *testing.T) {
	start := ts(t, "2026-01-15T10:00:00Z")
	wall := time.Unix(1_000_000, 0)
	r := New(Options{Clock: simtime.NewRunning(start, func() time.Time { return wall }), TransferWindow: autoWin})
	mustRegistrant(t, r, "regc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", AuthInfo: "pw-ex"})
	require.NoError(t, err)
	_, err = xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	wall = wall.Add(14 * time.Second)
	assert.Equal(t, "reg-a", infoClID(t, r, "example.com").ClID)
	wall = wall.Add(time.Second)
	assert.Equal(t, "reg-b", infoClID(t, r, "example.com").ClID)
}

func TestAutoApproveAfterManualApprove(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: autoWin})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	_, err = r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	r.mu.RLock()
	assert.True(t, r.nextTransfer.IsZero())
	r.mu.RUnlock()
	r.clock.Advance(time.Hour)
	for _, cl := range []string{"reg-a", "reg-b"} {
		assert.NotContains(t, texts(r, cl), MsgTransferAutoApproved)
	}
}
