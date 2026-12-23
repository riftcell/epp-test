//go:build unit

package rri_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/registrar"
)

// authInfo2Sample is the scenario snippet shown in the docs (the adapter needs admin_url in the registrar config).
const authInfo2Sample = `- name: authinfo2
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: authinfo2
  expect:
    code: 1000
- name: chprov
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: chprov
    auth_info: "${authinfo2.AuthInfo}"
    holders: ["DENIC-1000002-HOLDER"]
    nameservers: ["ns1.example.net", "ns2.example.net"]
  expect:
    code: 1000`

func TestSampleAuthInfo2(t *testing.T) {
	var steps []struct {
		Op string `yaml:"op"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(authInfo2Sample), &steps))
	require.Len(t, steps, 2)

	t.Run("denic-test preset", func(t *testing.T) {
		sim := startSim(t, "denic-test")
		_ = ownerWithDomain(t, sim)
		oc := rawClient(t, sim, owner)

		b := adapterFor(t, sim, gainer, sim.AdminURL())
		mkHolder(t, b, gainer)
		res, err := b.TransferDomain(t.Context(), registrar.DomainTransferRequest{Name: domain, Op: "authinfo2"})
		require.NoError(t, err)
		assert.Equal(t, "secret", res.AuthInfo)

		// The sponsor is told that an AuthInfo2 was requested.
		q := queueRead(t, oc, "authinfo2notify")
		assert.Equal(t, "authinfo2notify", q.FirstField("Msgtype"))

		_, err = b.TransferDomain(t.Context(), chprovReq(res.AuthInfo))
		require.NoError(t, err)
		requireRegAcc(t, sim, gainer)
	})

	t.Run("generic preset", func(t *testing.T) {
		sim := startSim(t, "generic")
		_ = ownerWithDomain(t, sim)
		b := adapterFor(t, sim, gainer, sim.AdminURL())
		res, err := b.TransferDomain(t.Context(), registrar.DomainTransferRequest{Name: domain, Op: "authinfo2"})
		require.NoError(t, err)
		assert.NotEqual(t, "secret", res.AuthInfo)
		assert.Len(t, res.AuthInfo, 16)
	})
}
