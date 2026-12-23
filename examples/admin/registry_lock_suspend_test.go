//go:build unit

package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the registry lock and registry suspend doc sections: it walks
// lock -> poll -> unlock -> poll and suspend -> reinstate with the four poll classes enabled.

// msgID extracts the queue message id from a poll response.
func msgID(t *testing.T, resp string) string {
	t.Helper()
	m := msgIDRe.FindStringSubmatch(resp)
	require.NotNil(t, m, resp)
	return m[1]
}

func infoDomainXML(name string) string {
	return eppOpen + `<info><domain:info xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name></domain:info></info>` + eppClose("I-1")
}

func deleteDomainXML(name string) string {
	return eppOpen + `<delete><domain:delete xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name></domain:delete></delete>` + eppClose("D-1")
}

func updateAuthXML(name, pw string) string {
	return eppOpen + `<update><domain:update xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name><domain:chg><domain:authInfo><domain:pw>` + pw +
		`</domain:pw></domain:authInfo></domain:chg></domain:update></update>` + eppClose("U-1")
}

// TestRegistryLockAndSuspend exercises the lock, unlock, suspend and reinstate admin calls end to end.
func TestRegistryLockAndSuspend(t *testing.T) {
	ctx := context.Background()
	sim := startSim(t, eppmock.WithSeedYAML([]byte(baseSeed)), eppmock.WithAdmin(""),
		eppmock.WithPollEvents("registry_lock", "registry_unlock", "suspend", "reinstate"))
	c := admin.New(sim.AdminURL(), "")
	conn, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)

	pollOne := func(t *testing.T, want string) {
		t.Helper()
		r := send(t, conn, pollReqXML())
		require.Contains(t, r, `code="1301"`)
		assert.Contains(t, r, want)
		assert.Contains(t, send(t, conn, pollAckXML(msgID(t, r))), `code="1000"`)
	}

	t.Run("lock", func(t *testing.T) {
		require.Contains(t, send(t, conn, createXML("locked.example", "pw1")), `code="1000"`)

		require.NoError(t, c.LockDomain(ctx, "reg-a", "locked.example"))
		pollOne(t, "Registry lock applied to domain locked.example.")
		info := send(t, conn, infoDomainXML("locked.example"))
		for _, s := range []string{"serverDeleteProhibited", "serverTransferProhibited", "serverUpdateProhibited"} {
			assert.Contains(t, info, s)
		}
		assert.Contains(t, send(t, conn, deleteDomainXML("locked.example")), `code="2304"`)

		require.NoError(t, c.UnlockDomain(ctx, "reg-a", "locked.example"))
		pollOne(t, "Registry lock lifted from domain locked.example.")
		info = send(t, conn, infoDomainXML("locked.example"))
		assert.NotContains(t, info, "serverDeleteProhibited")
		assert.NotContains(t, info, "serverUpdateProhibited")
		assert.Contains(t, send(t, conn, deleteDomainXML("locked.example")), `code="1000"`)
	})

	t.Run("suspend", func(t *testing.T) {
		require.Contains(t, send(t, conn, createXML("held.example", "pw2")), `code="1000"`)

		require.NoError(t, c.SuspendDomain(ctx, "reg-a", "held.example"))
		pollOne(t, "Domain held.example suspended by the registry.")
		assert.Contains(t, send(t, conn, infoDomainXML("held.example")), "serverHold")
		// a registry suspension does not block registrar updates (D-07)
		assert.Contains(t, send(t, conn, updateAuthXML("held.example", "pw3")), `code="1000"`)

		require.NoError(t, c.ReinstateDomain(ctx, "reg-a", "held.example"))
		pollOne(t, "Domain held.example reinstated by the registry.")
		assert.NotContains(t, send(t, conn, infoDomainXML("held.example")), "serverHold")
	})

	t.Run("refusal", func(t *testing.T) {
		require.Contains(t, send(t, conn, createXML("twice.example", "pw4")), `code="1000"`)
		require.NoError(t, c.LockDomain(ctx, "reg-a", "twice.example"))
		err := c.LockDomain(ctx, "reg-a", "twice.example")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "already")
	})
}
