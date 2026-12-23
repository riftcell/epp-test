//go:build unit

package admin_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the verification case doc section. Each test runs against the in-process
// simulator on the virtual clock, so no network and no waiting is involved.

const caseSeed = baseSeed + `
domains:
  - name: example.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ex
    exDate: "+400d"
  - name: other.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ot
    exDate: "+400d"
`

const day = 24 * time.Hour

func caseSim(t *testing.T, opts ...eppmock.SimOption) (*eppmock.SimServer, func(string) string) {
	t.Helper()
	opts = append([]eppmock.SimOption{eppmock.WithSeedYAML([]byte(caseSeed))}, opts...)
	sim := startSim(t, opts...)
	conn, resp := loginAs(t, sim, "reg-a", "pw")
	require.Contains(t, resp, `code="1000"`)
	return sim, func(x string) string { return send(t, conn, x) }
}

func pollConn(t *testing.T, sim *eppmock.SimServer) net.Conn {
	t.Helper()
	conn, resp := loginAs(t, sim, "reg-a", "pw")
	require.Contains(t, resp, `code="1000"`)
	return conn
}

func TestVerificationCase_NicatDefaultsHoldThenDelete(t *testing.T) {
	sim, a := caseSim(t, eppmock.WithProfile("nicat"))
	_, err := sim.OpenVerificationCase("reg-a", "example.com", eppmock.VerificationDeadline{}, eppmock.VerificationDeadline{})
	require.NoError(t, err)

	info := a(infoDomainXML("example.com"))
	assert.Contains(t, info, `s="pending"`)
	assert.Contains(t, info, "actionDate")
	assert.NotContains(t, info, `s="serverHold"`)

	_, err = sim.Advance(21 * day)
	require.NoError(t, err)
	info = a(infoDomainXML("example.com"))
	assert.Contains(t, info, `s="serverHold"`)
	assert.Contains(t, info, `<domain:status s="serverHold"`)

	_, err = sim.Advance(30 * day)
	require.NoError(t, err)
	assert.Contains(t, a(infoDomainXML("example.com")), `code="2303"`)

	// open, hold and delete messages are queued in time order
	msgs := drainPoll(t, pollConn(t, sim))
	require.Len(t, msgs, 3)
	assert.Contains(t, msgs[1], "serverHold")
}

func TestVerificationCase_NicatReportClosesCase(t *testing.T) {
	sim, a := caseSim(t, eppmock.WithProfile("nicat"))
	_, err := sim.OpenVerificationCase("reg-a", "example.com", eppmock.VerificationDeadline{}, eppmock.VerificationDeadline{})
	require.NoError(t, err)
	_, err = sim.Advance(22 * day)
	require.NoError(t, err)
	require.Contains(t, a(infoDomainXML("example.com")), `s="serverHold"`)

	// a failed report changes nothing
	require.Contains(t, a(nicatReportXML("con1", "failure", sim.Now())), `code="1000"`)
	assert.Contains(t, a(infoDomainXML("example.com")), `s="serverHold"`)

	require.Contains(t, a(nicatReportXML("con1", "success", sim.Now())), `code="1000"`)
	info := a(infoDomainXML("example.com"))
	assert.NotContains(t, info, `s="serverHold"`)
	assert.NotContains(t, info, `s="pending"`)

	// the hold and the close message are queued, and the later deadline never fires
	_, err = sim.Advance(60 * day)
	require.NoError(t, err)
	assert.Contains(t, a(infoDomainXML("example.com")), `code="1000"`)
	msgs := strings.Join(drainPoll(t, pollConn(t, sim)), "\n")
	assert.Contains(t, msgs, "serverHold")
}

func TestVerificationCase_GenericNeedsDeadlines(t *testing.T) {
	sim, a := caseSim(t)
	_, err := sim.OpenVerificationCase("reg-a", "example.com", eppmock.VerificationDeadline{}, eppmock.VerificationDeadline{})
	require.Error(t, err)

	vc, err := sim.OpenVerificationCase("reg-a", "example.com",
		eppmock.VerificationDeadline{After: 5 * day}, eppmock.VerificationDeadline{After: 10 * day})
	require.NoError(t, err)
	assert.Equal(t, vc.Opened.Add(5*day), vc.Deactivation)
	assert.Equal(t, vc.Opened.Add(15*day), vc.Deletion)

	_, err = sim.OpenVerificationCase("reg-a", "example.com", eppmock.VerificationDeadline{After: day}, eppmock.VerificationDeadline{After: day})
	require.Error(t, err, "at most one open case per domain")

	_, err = sim.Advance(6 * day)
	require.NoError(t, err)
	assert.Contains(t, a(infoDomainXML("example.com")), `s="serverHold"`)
	require.NoError(t, sim.ReportVerificationCase("reg-a", "example.com"))
	assert.NotContains(t, a(infoDomainXML("example.com")), `s="serverHold"`)
	_, err = sim.Advance(30 * day)
	require.NoError(t, err)
	assert.Contains(t, a(infoDomainXML("example.com")), `code="1000"`)
}

func TestVerificationCase_InternetxPollCarriesNotify(t *testing.T) {
	sim, a := caseSim(t, eppmock.WithProfile("internetx"))
	_, err := sim.OpenVerificationCase("reg-a", "example.com",
		eppmock.VerificationDeadline{After: day}, eppmock.VerificationDeadline{After: day})
	require.NoError(t, err)
	got := a(pollReqXML())
	assert.Contains(t, got, "caseVerificationNotify")
}

func TestVerificationCase_OneJumpQueuesHoldThenDelete(t *testing.T) {
	sim, a := caseSim(t)
	vc, err := sim.OpenVerificationCase("reg-a", "example.com",
		eppmock.VerificationDeadline{After: 2 * day}, eppmock.VerificationDeadline{After: 3 * day})
	require.NoError(t, err)
	_, err = sim.Advance(10 * day)
	require.NoError(t, err)
	assert.Contains(t, a(infoDomainXML("example.com")), `code="2303"`)

	msgs := drainPoll(t, pollConn(t, sim))
	require.GreaterOrEqual(t, len(msgs), 3, "open, hold and delete")
	assert.Contains(t, strings.Join(msgs, "\n"), vc.Deactivation.UTC().Format("2006-01-02T15:04:05"))
	assert.Contains(t, strings.Join(msgs, "\n"), vc.Deletion.UTC().Format("2006-01-02T15:04:05"))
}
