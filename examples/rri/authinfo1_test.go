//go:build unit

package rri_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/registrar"
)

// authInfo1Sample is the scenario snippet shown in the docs.
const authInfo1Sample = `- name: authinfo1
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: authinfo1
    auth_info: "Transfer-2026"
    auth_info_expire: 2026-01-20
  expect:
    code: 1000`

func TestSampleAuthInfo1(t *testing.T) {
	var steps []struct {
		Op     string         `yaml:"op"`
		Params map[string]any `yaml:"params"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(authInfo1Sample), &steps))
	require.Len(t, steps, 1)
	require.Equal(t, "transfer_domain", steps[0].Op)

	ctx := context.Background()
	sim := startSim(t, "denic-test")
	a := ownerWithDomain(t, sim)

	// The owner creates AuthInfo1 with an explicit expiry.
	_, err := a.TransferDomain(ctx, registrar.DomainTransferRequest{Name: domain, Op: "authinfo1", AuthInfo: "Transfer-2026", AuthInfoExpire: "2026-01-20"})
	require.NoError(t, err)

	// The gaining RegAcc takes the domain over with the same plaintext.
	b := adapterFor(t, sim, gainer, "")
	mkHolder(t, b, gainer)
	_, err = b.TransferDomain(ctx, chprovReq("Transfer-2026"))
	require.NoError(t, err)

	requireRegAcc(t, sim, gainer)

	// Expiry: a fresh domain with a code that is left unused past its date.
	sim2 := startSim(t, "denic-test")
	a2 := ownerWithDomain(t, sim2)
	_, err = a2.TransferDomain(ctx, registrar.DomainTransferRequest{Name: domain, Op: "authinfo1", AuthInfo: "Transfer-2026", AuthInfoExpire: "2026-01-20"})
	require.NoError(t, err)
	_, err = sim2.Advance(30 * 24 * time.Hour)
	require.NoError(t, err)
	b2 := adapterFor(t, sim2, gainer, "")
	mkHolder(t, b2, gainer)
	_, err = b2.TransferDomain(ctx, chprovReq("Transfer-2026"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AuthInfo does not match")
}
