//go:build unit

package eppsim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func pendingMsg(t *testing.T, o store.Options, approve bool, trid store.TRID) (store.Message, string) {
	t.Helper()
	o.Clock = simtime.New(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	o.PendingActions = store.PendingCreate
	r := store.New(o)
	_, err := r.CreateContact("reg-a", store.ContactCreate{ID: "cont1", Email: strp("a@b.de"), AuthInfo: strp("pw"),
		Postal: []store.PostalInfoInput{{Type: "int", Name: strp("N"), Addr: &store.AddrInput{City: strp("Berlin"), CC: strp("DE")}}}})
	require.NoError(t, err)
	_, err = r.CreateDomain("reg-a", store.DomainCreate{Name: "a.com", Registrant: "cont1", TRID: trid})
	require.NoError(t, err)
	if approve {
		require.NoError(t, r.ApprovePending("a.com"))
	} else {
		require.NoError(t, r.DenyPending("a.com"))
	}
	m, _, ok := r.PollReq("reg-a")
	require.True(t, ok)
	out := string(result.Build(result.Spec{Code: result.CodeAckToDequeue, SvTRID: "s", MsgQ: msgQFull(m, 1), ResData: messageResData(m), Ext: m.Ext}))
	return m, out
}

func strp(s string) *string { return &s }

func TestPendingPanDataWire(t *testing.T) {
	_, out := pendingMsg(t, store.Options{}, true, store.TRID{Cl: "cl-7", Sv: "sv-7"})
	assert.Contains(t, out, `<domain:name paResult="1">a.com</domain:name>`)
	assert.Contains(t, out, `<domain:paTRID><clTRID>cl-7</clTRID><svTRID>sv-7</svTRID></domain:paTRID>`)
	assert.Contains(t, out, `<domain:paDate>2026-01-15T10:00:00Z</domain:paDate>`)
	assert.Contains(t, out, `<msg>Pending create for domain a.com: approved.</msg>`)

	_, out = pendingMsg(t, store.Options{}, false, store.TRID{Cl: "cl-7", Sv: "sv-7"})
	assert.Contains(t, out, `paResult="0"`)
}

func TestPendingPanDataNoClTRID(t *testing.T) {
	_, out := pendingMsg(t, store.Options{}, true, store.TRID{Sv: "sv-7"})
	assert.Contains(t, out, `<domain:paTRID><svTRID>sv-7</svTRID></domain:paTRID>`)
	assert.False(t, strings.Contains(out, "<clTRID>cl"), out)
}

func TestPendingTemplateChangesOnlyText(t *testing.T) {
	_, plain := pendingMsg(t, store.Options{}, true, store.TRID{Cl: "c", Sv: "s"})
	_, tpl := pendingMsg(t, store.Options{PollTemplates: map[string]string{"pending_action": "custom {name}"}}, true, store.TRID{Cl: "c", Sv: "s"})
	assert.Contains(t, tpl, `<msg>custom a.com</msg>`)
	assert.Equal(t, strings.Replace(plain, "Pending create for domain a.com: approved.", "custom a.com", 1), tpl)
	require.NoError(t, store.ValidatePollTemplates(map[string]string{"pending_action": "{action} {name} {result} {registrar} {date}"}))
}
