//go:build unit

package admin_test

import (
	"context"
	"crypto/tls"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the pending-action documentation section: commands the registry has not yet
// decided answer 1001, an operator approves or denies through ApprovePending/DenyPending (in process) or the admin
// API, and the requester learns the outcome from a domain:panData poll message carrying its clTRID and the svTRID
// of the original response.

var (
	paTRIDRe  = regexp.MustCompile(`<domain:paTRID><clTRID>([^<]*)</clTRID><svTRID>([^<]*)</svTRID></domain:paTRID>`)
	svTRIDRe  = regexp.MustCompile(`<svTRID>([^<]*)</svTRID>`)
	exDateRe  = regexp.MustCompile(`<domain:exDate>([^<]*)</domain:exDate>`)
	paResultT = `paResult="1"`
	paResultF = `paResult="0"`
)

func pendCmd(verb, inner, clTRID string) string {
	return eppOpen + `<` + verb + `>` + inner + `</` + verb + `>` + eppClose(clTRID)
}

func pendCreate(name, clTRID string) string {
	return pendCmd("create", `<domain:create xmlns:domain="`+domainNS+`"><domain:name>`+name+
		`</domain:name><domain:period unit="y">1</domain:period><domain:registrant>con1</domain:registrant>`+
		`<domain:authInfo><domain:pw>pw-1</domain:pw></domain:authInfo></domain:create>`, clTRID)
}

func pendInfo(name, clTRID string) string {
	return pendCmd("info", `<domain:info xmlns:domain="`+domainNS+`"><domain:name>`+name+`</domain:name></domain:info>`, clTRID)
}

func pendRenew(name, curExp, clTRID string) string {
	return pendCmd("renew", `<domain:renew xmlns:domain="`+domainNS+`"><domain:name>`+name+
		`</domain:name><domain:curExpDate>`+curExp+`</domain:curExpDate><domain:period unit="y">1</domain:period></domain:renew>`, clTRID)
}

func pendUpdate(name, clTRID string) string {
	return pendCmd("update", `<domain:update xmlns:domain="`+domainNS+`"><domain:name>`+name+
		`</domain:name><domain:chg><domain:authInfo><domain:pw>pw-new</domain:pw></domain:authInfo></domain:chg></domain:update>`, clTRID)
}

func pendTransfer(name, op, pw, clTRID string) string {
	inner := `<domain:transfer xmlns:domain="` + domainNS + `"><domain:name>` + name + `</domain:name>`
	if pw != "" {
		inner += `<domain:authInfo><domain:pw>` + pw + `</domain:pw></domain:authInfo>`
	}
	return eppOpen + `<transfer op="` + op + `">` + inner + `</domain:transfer></transfer>` + eppClose(clTRID)
}

// drain polls and acks until the queue is empty and returns every response concatenated.
func drain(t *testing.T, conn *tls.Conn) string {
	t.Helper()
	var all string
	for i := 0; i < 10; i++ {
		got := send(t, conn, pollReqXML())
		m := msgIDRe.FindStringSubmatch(got)
		if m == nil {
			return all
		}
		all += got
		require.Contains(t, send(t, conn, pollAckXML(m[1])), `code="1000"`)
	}
	t.Fatal("poll queue did not drain")
	return ""
}

func TestPendingActions(t *testing.T) {
	ctx := context.Background()
	sim := startSim(t, eppmock.WithSeedYAML([]byte(baseSeed)), eppmock.WithAdmin(""), eppmock.WithPendingActions("all"))
	c := admin.New(sim.AdminURL(), "")
	a, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	b, resp := loginAs(t, sim, "reg-b", "secret")
	require.Contains(t, resp, `code="1000"`)

	t.Run("createApprove", func(t *testing.T) {
		got := send(t, a, pendCreate("new.example", "CL-1"))
		require.Contains(t, got, `code="1001"`)
		sv := svTRIDRe.FindStringSubmatch(got)
		require.NotNil(t, sv, got)
		assert.Contains(t, send(t, a, pendInfo("new.example", "CL-2")), "pendingCreate")

		require.NoError(t, sim.ApprovePending("", "new.example"))
		poll := drain(t, a)
		assert.Contains(t, poll, paResultT)
		m := paTRIDRe.FindStringSubmatch(poll)
		require.NotNil(t, m, poll)
		assert.Equal(t, "CL-1", m[1])
		assert.Equal(t, sv[1], m[2])
		info := send(t, a, pendInfo("new.example", "CL-3"))
		assert.Contains(t, info, `code="1000"`)
		assert.NotContains(t, info, "pendingCreate")
	})

	t.Run("createDenyViaAdminAPI", func(t *testing.T) {
		require.Contains(t, send(t, a, pendCreate("denied.example", "CL-4")), `code="1001"`)
		require.NoError(t, c.DenyPending(ctx, "", "denied.example"))
		poll := drain(t, a)
		assert.Contains(t, poll, paResultF)
		assert.Contains(t, send(t, a, pendInfo("denied.example", "CL-5")), `code="2303"`)
		// nothing pending any more
		assert.ErrorContains(t, c.ApprovePending(ctx, "", "denied.example"), "no pending action")
	})

	t.Run("renewAndUpdate", func(t *testing.T) {
		info := send(t, a, pendInfo("new.example", "CL-6"))
		m := exDateRe.FindStringSubmatch(info)
		require.NotNil(t, m, info)
		before := m[1]
		cur := before
		if len(cur) >= 10 {
			cur = cur[:10]
		}
		require.Contains(t, send(t, a, pendRenew("new.example", cur, "CL-7")), `code="1001"`)
		// the domain is pending: other transforms are refused until the action is resolved
		assert.Contains(t, send(t, a, pendUpdate("new.example", "CL-8")), `code="2304"`)
		require.NoError(t, sim.ApprovePending("", "new.example"))
		assert.Contains(t, drain(t, a), paResultT)
		after := exDateRe.FindStringSubmatch(send(t, a, pendInfo("new.example", "CL-9")))
		require.NotNil(t, after)
		assert.NotEqual(t, before, after[1])

		require.Contains(t, send(t, a, pendUpdate("new.example", "CL-10")), `code="1001"`)
		require.NoError(t, sim.ApprovePending("", "new.example"))
		assert.Contains(t, drain(t, a), paResultT)
		assert.Contains(t, send(t, a, pendInfo("new.example", "CL-11")), "pw-new")
	})

	t.Run("transferGate", func(t *testing.T) {
		got := send(t, b, pendTransfer("new.example", "request", "pw-new", "CL-12"))
		require.Contains(t, got, `code="1001"`)
		// the gaining request is held by the registry; the losing registrar sees nothing yet
		assert.NotContains(t, send(t, a, pollReqXML()), "trnData")
		require.NoError(t, sim.ApprovePending("reg-b", "new.example"))
		poll := drain(t, b)
		assert.Contains(t, poll, paResultT)
		m := paTRIDRe.FindStringSubmatch(poll)
		require.NotNil(t, m, poll)
		assert.Equal(t, "CL-12", m[1])

		assert.Contains(t, send(t, a, pollReqXML()), "trnData")
		assert.Contains(t, send(t, a, pendTransfer("new.example", "approve", "", "CL-13")), `code="1000"`)
		assert.Contains(t, drain(t, b), "trnData")
	})

	t.Run("pendingDomainRefusesCommands", func(t *testing.T) {
		require.Contains(t, send(t, a, pendCreate("busy.example", "CL-14")), `code="1001"`)
		assert.Contains(t, send(t, a, pendUpdate("busy.example", "CL-15")), `code="2304"`)
		require.NoError(t, sim.DenyPending("", "busy.example"))
	})
}
