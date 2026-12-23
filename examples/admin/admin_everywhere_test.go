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

// setPasswordSample and adminStatelessSample are the snippets shown in the docs.
const setPasswordSample = `c := admin.New(sim.AdminURL(), "")
err := c.SetPassword(ctx, "reg-a", "pw-new") // old password now fails with 2200
err = c.Reset(ctx)                           // restores the startup password`

const adminStatelessSample = `c := admin.New(sim.AdminURL(), "")
info, err := c.Sessions(ctx) // works on every configuration
_, err = c.Settle(ctx)`

// TestSetPasswordThroughAdmin changes a registrar password at runtime (LIFE-10).
func TestSetPasswordThroughAdmin(t *testing.T) {
	ctx := context.Background()
	sim := startSim(t, eppmock.WithStrictAuth(map[string]string{"reg-a": "pw-a"}), eppmock.WithAdmin(""))
	c := admin.New(sim.AdminURL(), "")

	require.NoError(t, c.SetPassword(ctx, "reg-a", "pw-new"))
	_, resp := loginAs(t, sim, "reg-a", "pw-a")
	assert.Contains(t, resp, `code="2200"`)
	_, resp = loginAs(t, sim, "reg-a", "pw-new")
	assert.Contains(t, resp, `code="1000"`)

	require.NoError(t, c.Reset(ctx))
	_, resp = loginAs(t, sim, "reg-a", "pw-a")
	assert.Contains(t, resp, `code="1000"`)
}

// TestResetRegistrarThroughAdmin resets one registrar over HTTP; global scope reports how to enable it.
func TestResetRegistrarThroughAdmin(t *testing.T) {
	ctx := context.Background()
	sim := startSim(t, eppmock.WithStateScope("registrar"), eppmock.WithAdmin(""))
	c := admin.New(sim.AdminURL(), "")
	require.NoError(t, c.ResetRegistrar(ctx, "reg-a"))

	global := startSim(t, eppmock.WithAdmin(""))
	err := admin.New(global.AdminURL(), "").ResetRegistrar(ctx, "reg-a")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--state-scope registrar")
}

// TestAdminClientSettleAndSessions covers the read-style admin routes.
func TestAdminClientSettleAndSessions(t *testing.T) {
	ctx := context.Background()
	sim := startSim(t, eppmock.WithAdmin(""))
	c := admin.New(sim.AdminURL(), "")

	out, err := c.Settle(ctx)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"now"`)

	_, _ = loginAs(t, sim, "reg-a", "secret")
	out, err = c.Sessions(ctx)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"registrars"`)
	assert.Contains(t, string(out), "reg-a")

	// Fault configuration is served by the same admin plane.
	_, err = c.Faults(ctx)
	require.NoError(t, err)
}
