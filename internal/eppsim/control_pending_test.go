//go:build unit

package eppsim

import (
	"errors"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

var panTRIDRe = regexp.MustCompile(`<domain:paTRID><clTRID>([^<]*)</clTRID><svTRID>([^<]*)</svTRID></domain:paTRID>`)

var msgIDRe = regexp.MustCompile(`<msgQ count="\d+" id="(\d+)">`)

// drainPoll polls and acks until the queue is empty and returns every response concatenated.
func drainPoll(t *testing.T, c func(string) string) string {
	t.Helper()
	var all string
	for i := 0; i < 10; i++ {
		got := c(eppCmd(`<poll op="req"/>`, "DR-"+string(rune(97+i))))
		m := msgIDRe.FindStringSubmatch(got)
		if m == nil {
			return all
		}
		all += got
		require.Contains(t, c(eppCmd(`<poll op="ack" msgID="`+m[1]+`"/>`, "DA-"+string(rune(97+i)))), `code="1000"`)
	}
	t.Fatal("poll queue did not drain")
	return all
}

func pendingTransferCfg(t *testing.T, scope StateScope) Config {
	cfg := fixedCfg(t)
	cfg.PendingActions = "transfer"
	cfg.StateScope = scope
	return cfg
}

// TestPendingTransferGlobalScope covers approve and deny with the stored TRIDs on the wire.
func TestPendingTransferGlobalScope(t *testing.T) {
	s, _, conn := transferFixture(t, pendingTransferCfg(t, ScopeGlobal))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)

	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "REQ-1"))
	assert.Contains(t, got, `code="1001"`)
	assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-1")), `code="2304"`)
	assert.Contains(t, a(domTransfer("example.com", "query", "", "", "", "X-2")), `<domain:trStatus>pending</domain:trStatus>`)
	assert.NotContains(t, a(eppCmd(`<poll op="req"/>`, "P-0")), `domain:trnData`)

	require.NoError(t, s.ApprovePending("", "example.com"))
	poll := drainPoll(t, b)
	assert.Contains(t, poll, `<domain:name paResult="1">example.com</domain:name>`)
	m := panTRIDRe.FindStringSubmatch(poll)
	require.NotNil(t, m, poll)
	assert.Equal(t, "REQ-1", m[1])
	assert.Contains(t, got, "<svTRID>"+m[2]+"</svTRID>")

	// the normal flow continues: the losing registrar sees the request and approves
	assert.Contains(t, a(eppCmd(`<poll op="req"/>`, "P-2")), `domain:trnData`)
	assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-3")), `code="1000"`)

	// deny variant on a second domain
	require.Contains(t, a(domCreatePW("other.com", "pw-o", "C-1")), `code="1000"`)
	require.Contains(t, b(domTransfer("other.com", "request", "pw-o", "", "", "REQ-2")), `code="1001"`)
	require.NoError(t, s.DenyPending("", "other.com"))
	deny := drainPoll(t, b)
	assert.Contains(t, deny, `<domain:name paResult="0">other.com</domain:name>`)
	assert.NotContains(t, deny, "Transfer requested")
	info := a(domInfo("other.com", "", "", "I-1"))
	assert.NotContains(t, info, "pendingTransfer")
	assert.Contains(t, info, `<domain:clID>reg-a</domain:clID>`)
}

// TestPendingTransferRegistrarScope: the pending record and the panData live in the requester's registry.
func TestPendingTransferRegistrarScope(t *testing.T) {
	sd := mustSeed(t, `
contacts:
  - id: regc1
    clID: reg-a
    postalInfo: [{type: int, name: Test, addr: {city: Berlin, cc: DE}}]
    email: a@example.com
domains:
  - name: example.com
    clID: reg-a
    registrant: regc1
    authInfo: pw-ex
`)
	cfg := pendingTransferCfg(t, ScopeRegistrar)
	cfg.Seed = sd
	s, _, conn := transferFixture(t, cfg)
	b := conn("reg-b")
	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "REQ-1"))
	require.Contains(t, got, `code="1001"`)

	// the sponsor's registry holds nothing pending
	err := s.ApprovePending("reg-a", "example.com")
	var se *store.Error
	require.True(t, errors.As(err, &se))
	assert.Equal(t, store.KindNotFound, se.Kind)
	assert.ErrorIs(t, s.ApprovePending("", "example.com"), ErrNeedRegistrar)

	require.NoError(t, s.ApprovePending("reg-b", "example.com"))
	msgs := s.registryFor("reg-b").Snapshot()
	assert.Empty(t, msgs.Pending)
	poll := drainPoll(t, b)
	assert.Contains(t, poll, `<domain:name paResult="1">example.com</domain:name>`)
	m := panTRIDRe.FindStringSubmatch(poll)
	require.NotNil(t, m, poll)
	assert.Equal(t, "REQ-1", m[1])
	assert.Contains(t, got, "<svTRID>"+m[2]+"</svTRID>")
	// A's registry queue holds no panData
	_, _, ok := s.registryFor("reg-a").PollReq("reg-a")
	assert.False(t, ok)
}

func TestPendingScopeErrors(t *testing.T) {
	cfg := ctlCfg(nil)
	cfg.StateScope = ScopeConnection
	assert.ErrorIs(t, New(cfg).ApprovePending("", "a.com"), ErrConnectionScope)
	assert.ErrorIs(t, New(cfg).DenyPending("", "a.com"), ErrConnectionScope)
	cfg = ctlCfg(nil)
	cfg.Mode = ModeStateless
	assert.ErrorIs(t, New(cfg).ApprovePending("", "a.com"), ErrStateless)
}

// TestPendingPanDataWithoutPollEvents: panData is delivered with --poll-events unset (covered by the global test,
// which sets no PollEvents).
func TestPendingPanDataWithoutPollEvents(t *testing.T) {
	cfg := pendingTransferCfg(t, ScopeGlobal)
	require.Empty(t, cfg.PollEvents)
	s, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "R")), `code="1001"`)
	require.NoError(t, s.DenyPending("", "example.com"))
	assert.Contains(t, drainPoll(t, b), `paResult="0"`)
}

// TestStateListsPending: GET /state content lists pending actions with TRIDs and drops them after resolution.
func TestStateListsPending(t *testing.T) {
	s, _, conn := transferFixture(t, pendingTransferCfg(t, ScopeGlobal))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)

	st, err := s.State("")
	require.NoError(t, err)
	assert.Empty(t, st.Pending)

	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "REQ-1")), `code="1001"`)
	st, err = s.State("")
	require.NoError(t, err)
	require.Len(t, st.Pending, 1)
	p := st.Pending[0]
	assert.Equal(t, "example.com", p.Domain)
	assert.Equal(t, "reg-b", p.Requester)
	assert.Equal(t, "REQ-1", p.ClTRID)
	assert.NotEmpty(t, p.SvTRID)
	assert.NotEmpty(t, p.Kind)

	require.NoError(t, s.DenyPending("", "example.com"))
	st, err = s.State("")
	require.NoError(t, err)
	assert.Empty(t, st.Pending)
	err = s.ApprovePending("", "example.com")
	var se *store.Error
	require.True(t, errors.As(err, &se))
	assert.Equal(t, store.KindNotFound, se.Kind)
}
