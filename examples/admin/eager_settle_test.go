//go:build unit

package admin_test

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// eagerSettleSample is the snippet shown in the docs.
const eagerSettleSample = `sim := eppmock.NewSimServer(t, eppmock.WithTransferWindow(15*time.Second))
// ... registrar B requests the transfer ...
_, err := sim.Advance(15 * time.Second) // approves it now, no dummy command needed
st, _ := sim.State("")
d, _ := st.Domain("moved.test") // d.ClID == "reg-b"`

var msgIDRe = regexp.MustCompile(`<msgQ count="\d+" id="([^"]+)"`)

// TestEagerSettleNoDummyCommand shows a transfer auto-approved by Advance alone (STATE-07).
func TestEagerSettleNoDummyCommand(t *testing.T) {
	sim := startSim(t, eppmock.WithSeedYAML([]byte(baseSeed)), eppmock.WithTransferWindow(15*time.Second))
	a, _ := loginAs(t, sim, "reg-a", "secret")
	b, _ := loginAs(t, sim, "reg-b", "secret")
	require.Contains(t, send(t, a, createXML("moved.test", "pw-1")), `code="1000"`)
	require.Contains(t, send(t, b, transferRequestXML("moved.test", "pw-1")), `code="1001"`)

	_, err := sim.Advance(15 * time.Second)
	require.NoError(t, err)

	// No EPP command was sent after Advance: the state already shows the new sponsor.
	st, err := sim.State("")
	require.NoError(t, err)
	d, ok := st.Domain("moved.test")
	require.True(t, ok)
	assert.Equal(t, "reg-b", d.ClID)

	// reg-a's queue: the request notice first, then the auto-approval.
	got := send(t, a, pollReqXML())
	assert.Contains(t, got, "Transfer requested.")
	m := msgIDRe.FindStringSubmatch(got)
	require.NotNil(t, m, got)
	require.Contains(t, send(t, a, pollAckXML(m[1])), `code="1000"`)
	got = send(t, a, pollReqXML())
	assert.Contains(t, got, `code="1301"`)
	assert.Contains(t, got, "Transfer auto-approved.")

	require.NoError(t, sim.Settle())
	require.NoError(t, sim.Settle())
}
