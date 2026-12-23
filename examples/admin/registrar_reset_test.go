//go:build unit

package admin_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// registrarResetSample is the snippet shown in the docs.
const registrarResetSample = `sim := eppmock.NewSimServer(t, eppmock.WithStateScope("registrar"))
// reg-a and reg-b are logged in on separate connections
err := sim.ResetRegistrar("reg-a") // reg-a's registry and sessions only
// reg-b keeps its session and its data`

// TestResetOneRegistrarBesideParallel resets reg-a while reg-b's session survives (MOCK-10).
func TestResetOneRegistrarBesideParallel(t *testing.T) {
	sim := startSim(t, eppmock.WithSeedYAML([]byte(baseSeed)), eppmock.WithStateScope("registrar"))
	a, _ := loginAs(t, sim, "reg-a", "secret")
	b, _ := loginAs(t, sim, "reg-b", "secret")
	require.Contains(t, send(t, a, createXML("a.test", "pw")), `code="1000"`)
	require.Contains(t, send(t, b, createXML("b.test", "pw")), `code="1000"`)
	before := sim.Sessions()

	require.NoError(t, sim.ResetRegistrar("reg-a"))

	_, err := eppmock.ReadFrame(a)
	assert.Error(t, err, "reg-a's connection is closed")
	assert.Contains(t, send(t, b, checkXML("b.test")), `code="1000"`)

	stA, err := sim.State("reg-a")
	require.NoError(t, err)
	assert.Empty(t, stA.Domains)
	stB, err := sim.State("reg-b")
	require.NoError(t, err)
	_, ok := stB.Domain("b.test")
	assert.True(t, ok)

	require.Eventually(t, func() bool {
		return sim.Sessions().Registrars["reg-a"].Disconnects == before.Registrars["reg-a"].Disconnects+1
	}, eppTimeout, 10*1e6)
	after := sim.Sessions()
	assert.Equal(t, before.Registrars["reg-b"], after.Registrars["reg-b"])

	t.Run("neverLoggedInIsNoop", func(t *testing.T) {
		require.NoError(t, sim.ResetRegistrar("nobody"))
	})
}
