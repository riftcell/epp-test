//go:build unit

package lifecycle_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
)

const seedInternetx = seedRegistrant + `
  - id: other-reg
    clID: other-registrar
    postalInfo:
      - type: int
        name: Other Reg
        addr:
          city: Vienna
          cc: AT
    email: other@example.test
domains:
  - name: lock-test.example
    clID: other-registrar
    registrant: other-reg
    authInfo: xferAuth1
    crDate: "-10d"
    exDate: "+2y"
`

func TestInternetxPack(t *testing.T) {
	sim := newPackSim(t, "internetx", seedInternetx, true)
	runPack(t, sim, "internetx.yaml")
}

// TestInternetxPackNeedsSwitch shows the pack depends on --lifecycle-defaults: without it a new domain has no addPeriod.
func TestInternetxPackNeedsSwitch(t *testing.T) {
	sim := newPackSim(t, "internetx", seedInternetx, false)
	a := newPackAdapter(t, sim)
	ctx := context.Background()

	_, err := a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "grace-test.example", Registrant: "conf-reg", Period: 1, AuthInfo: "domAuth99"})
	require.NoError(t, err)
	info, err := a.InfoDomain(ctx, "grace-test.example")
	require.NoError(t, err)
	assert.NotContains(t, info.RGPStatus, "addPeriod")
}

// TestInternetxStepSizeEquivalence checks one big clock jump and many small steps give the same state.
func TestInternetxStepSizeEquivalence(t *testing.T) {
	run := func(steps int, by string) any {
		sim := newPackSim(t, "internetx", seedInternetx, true)
		a := newPackAdapter(t, sim)
		_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{Name: "eq.example", Registrant: "conf-reg", Period: 1, AuthInfo: "domAuth99"})
		require.NoError(t, err)
		for range steps {
			_, err := sim.AdvanceBy(by)
			require.NoError(t, err)
		}
		st, err := sim.State("")
		require.NoError(t, err)
		for _, d := range st.Domains {
			if d.Name == "eq.example" {
				return d
			}
		}
		t.Fatal("eq.example missing from state")
		return nil
	}
	assert.Equal(t, run(1, "+60d"), run(60, "+1d"))
}
