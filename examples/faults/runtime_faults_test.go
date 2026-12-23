//go:build unit

package faults_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// runtimeFaults is the body sent with PUT /faults.
const runtimeFaults = `login_mode: always
`

// TestRuntimeFaultsViaAdmin changes faults while the server keeps running (FAULT-03): PUT /faults
// replaces the profile for connections opened afterwards, /reset leaves it, DELETE /faults clears it.
func TestRuntimeFaultsViaAdmin(t *testing.T) {
	ctx := context.Background()
	sim := startSim(t, eppmock.WithAdmin(""))
	cl := admin.New(sim.AdminURL(), "")

	// Before any fault, login works.
	_, resp := loginAs(t, sim, "reg-a")
	assert.Contains(t, resp, `code="1000"`)

	stored, err := cl.SetFaults(ctx, []byte(runtimeFaults), "application/yaml")
	require.NoError(t, err)
	assert.Contains(t, string(stored), "login_mode")

	// A new connection is denied (2200); the connection that logged in earlier is unaffected.
	_, resp = loginAs(t, sim, "reg-a")
	assert.Contains(t, resp, `code="2200"`)

	// A registry reset does not clear the fault profile.
	require.NoError(t, cl.Reset(ctx))
	_, resp = loginAs(t, sim, "reg-a")
	assert.Contains(t, resp, `code="2200"`)

	got, err := cl.Faults(ctx)
	require.NoError(t, err)
	assert.Contains(t, string(got), `"login_mode": "always"`)

	// DELETE /faults clears to an empty profile and logins work again.
	require.NoError(t, cl.ClearFaults(ctx))
	_, resp = loginAs(t, sim, "reg-a")
	assert.Contains(t, resp, `code="1000"`)

	// A typo is rejected with 400 and the message names the key.
	_, err = cl.SetFaults(ctx, []byte("login_mod: always\n"), "application/yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "login_mod")
}
