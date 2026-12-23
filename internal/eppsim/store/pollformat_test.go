//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePollFormat(t *testing.T) {
	for in, want := range map[string]PollFormat{"": PollFormatGeneric, "generic": PollFormatGeneric, "profile": PollFormatProfile} {
		got, err := ParsePollFormat(in)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := ParsePollFormat("bogus")
	require.ErrorContains(t, err, "generic or profile")
	assert.Equal(t, "profile", PollFormatProfile.String())
	assert.Equal(t, "generic", PollFormatGeneric.String())
}

func fmtReg(t *testing.T, f PollFormat, fn func(PollEventData) (PollPayload, bool), o Options) (*Registry, *[]PollEventData) {
	t.Helper()
	var seen []PollEventData
	o.PollFormat = f
	o.PollFormatter = func(e PollEventData) (PollPayload, bool) {
		seen = append(seen, e)
		if fn == nil {
			return PollPayload{}, false
		}
		return fn(e)
	}
	return caseReg(t, o), &seen
}

func TestEnqueueEventFormatModes(t *testing.T) {
	rep := func(PollEventData) (PollPayload, bool) {
		return PollPayload{ResData: "<x/>", Ext: "<e/>", ReplaceResData: true}, true
	}
	ext := func(PollEventData) (PollPayload, bool) { return PollPayload{Ext: "<e/>"}, true }
	at := time.Unix(1000, 0).UTC()
	view := &TransferView{Name: "a.com"}

	r, seen := fmtReg(t, PollFormatGeneric, rep, Options{})
	r.mu.Lock()
	r.enqueueEvent("reg-a", Message{Text: "t", Transfer: view}, PollEventData{Class: "domain_transfer"}, at)
	r.mu.Unlock()
	assert.Empty(t, *seen, "generic never calls the formatter")
	ms := drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, view, ms[0].Transfer)
	assert.Empty(t, ms[0].Ext)

	r, _ = fmtReg(t, PollFormatProfile, nil, Options{})
	r.mu.Lock()
	r.enqueueEvent("reg-a", Message{Text: "t", Transfer: view}, PollEventData{Class: "domain_transfer"}, at)
	r.mu.Unlock()
	ms = drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, view, ms[0].Transfer)
	assert.Empty(t, ms[0].Ext)

	r, _ = fmtReg(t, PollFormatProfile, rep, Options{})
	r.mu.Lock()
	r.enqueueEvent("reg-a", Message{Text: "t", Transfer: view}, PollEventData{Class: "domain_transfer"}, at)
	r.mu.Unlock()
	ms = drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Nil(t, ms[0].Transfer)
	assert.Equal(t, "<x/>", ms[0].ResData)

	r, _ = fmtReg(t, PollFormatProfile, ext, Options{})
	r.mu.Lock()
	r.enqueueEvent("reg-a", Message{Text: "t", Transfer: view}, PollEventData{Class: "domain_transfer"}, at)
	r.mu.Unlock()
	ms = drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, view, ms[0].Transfer)
	assert.Equal(t, "<e/>", ms[0].Ext)
}

func TestCasePayloadAlwaysThenFormatter(t *testing.T) {
	var order []string
	o := Options{
		PollFormat: PollFormatGeneric,
		CasePayload: func(_ PollEventData) (PollPayload, bool) {
			order = append(order, "case")
			return PollPayload{Ext: "<c/>"}, true
		},
	}
	r, _ := fmtReg(t, PollFormatGeneric, nil, o)
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	ms := drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, "<c/>", ms[0].Ext)
	assert.Equal(t, []string{"case"}, order)
}

func TestEveryEventSiteUsesHelper(t *testing.T) {
	var seen []PollEventData
	o := Options{
		PollFormat:    PollFormatProfile,
		PollEvents:    PollAll,
		PollFormatter: func(e PollEventData) (PollPayload, bool) { seen = append(seen, e); return PollPayload{}, false },
	}
	r := caseReg(t, o)
	pw := "pw-ex"
	_, err := r.TransferRequest("reg-b", DomainTransferReq{Name: "example.com", AuthInfo: &pw})
	require.NoError(t, err)
	_, err = r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	require.NoError(t, r.SuspendDomain("example.com"))
	require.NoError(t, r.ReinstateDomain("example.com"))
	require.NoError(t, r.LockDomain("example.com"))
	_, err = r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	settle(r, 5*day)

	got := map[string]PollEventData{}
	for _, e := range seen {
		got[e.Class] = e
	}
	for _, c := range []string{"domain_transfer", "suspend", "reinstate", "registry_lock", "verification_open", "verification_hold", "verification_delete"} {
		assert.Contains(t, got, c)
	}
	assert.NotNil(t, got["domain_transfer"].Transfer)
	assert.NotEmpty(t, got["registry_lock"].Statuses)
	assert.Equal(t, "example.com", got["verification_hold"].Domain)
	for c := range got {
		assert.Contains(t, PollTemplateClasses, c)
	}
}

func TestQuarantinePurgeClass(t *testing.T) {
	var seen []PollEventData
	r := qReg(t, Options{PollFormat: PollFormatProfile, PollFormatter: func(e PollEventData) (PollPayload, bool) {
		seen = append(seen, e)
		return PollPayload{}, false
	}})
	qQuarantined(t, r)
	settle(r, qDur+time.Hour)
	require.Len(t, seen, 1)
	assert.Equal(t, "quarantine_purge", seen[0].Class)
	assert.Equal(t, "example.com", seen[0].Domain)
}

func TestEnqueueAPIDoesNotFormat(t *testing.T) {
	r, seen := fmtReg(t, PollFormatProfile, nil, Options{})
	_, err := r.Enqueue("reg-a", Message{Text: "x"})
	require.NoError(t, err)
	assert.Empty(t, *seen)
}
