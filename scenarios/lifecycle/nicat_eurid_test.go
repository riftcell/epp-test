//go:build unit

package lifecycle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

// seedTransferCodes seeds two domains sponsored by another registrar; the pack scenarios age the codes with the clock.
const seedTransferCodes = seedRegistrant + `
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
  - name: old-code.example
    clID: other-registrar
    registrant: other-reg
    authInfo: oldCode1
    exDate: "+2y"
  - name: fresh-code.example
    clID: other-registrar
    registrant: other-reg
    authInfo: freshCode1
    exDate: "+2y"
`

func TestNicatPack(t *testing.T) {
	sim := newPackSim(t, "nicat", seedTransferCodes, true)
	runPack(t, sim, "nicat.yaml")
}

func TestEuridPack(t *testing.T) {
	sim := newPackSim(t, "eurid", seedTransferCodes, true)
	runPack(t, sim, "eurid.yaml")
}

// transferCode requests a transfer of old-code.example and returns the EPP result code (1000 on success).
func transferCode(t *testing.T, a *epp.GenericEPPAdapter) int {
	t.Helper()
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: "old-code.example", Op: "request", AuthInfo: "oldCode1"})
	if err == nil {
		return 1000
	}
	var ee *registrar.EPPError
	require.True(t, errors.As(err, &ee), "unexpected error: %v", err)
	return ee.Code
}

// TestNicatNoGraceUnderSwitch pins D-08: nicat sets no grace windows even with the switch on.
func TestNicatNoGraceUnderSwitch(t *testing.T) {
	sim := newPackSim(t, "nicat", seedTransferCodes, true)
	a := newPackAdapter(t, sim)
	ctx := context.Background()

	_, err := a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "no-grace.example", Registrant: "conf-reg", Period: 1, AuthInfo: "domAuth99"})
	require.NoError(t, err)
	info, err := a.InfoDomain(ctx, "no-grace.example")
	require.NoError(t, err)
	assert.Empty(t, info.RGPStatus)

	st, err := sim.State("")
	require.NoError(t, err)
	for _, d := range st.Domains {
		if d.Name == "no-grace.example" {
			assert.Nil(t, d.RGP, "no grace windows expected")
		}
	}
}

// TestNicatTTLOnlyWithSwitch shows the 21d rule is gated by --lifecycle-defaults: a 30 day old code still works without it.
func TestNicatTTLOnlyWithSwitch(t *testing.T) {
	for _, on := range []bool{false, true} {
		sim := newPackSim(t, "nicat", seedTransferCodes, on)
		a := newPackAdapter(t, sim)
		_, err := sim.AdvanceBy("+30d")
		require.NoError(t, err)
		want := 1000
		if on {
			want = 2202
		}
		assert.Equal(t, want, transferCode(t, a), "switch=%v", on)
	}
}

// TestEuridTTLWithoutSwitchUnchanged shows the eurid 40d rule is unconditional: a 41 day old code is refused with the switch off too.
func TestEuridTTLWithoutSwitchUnchanged(t *testing.T) {
	sim := newPackSim(t, "eurid", seedTransferCodes, false)
	a := newPackAdapter(t, sim)
	_, err := sim.AdvanceBy("+41d")
	require.NoError(t, err)
	assert.Equal(t, 2202, transferCode(t, a))
}
