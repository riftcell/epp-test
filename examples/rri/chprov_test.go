//go:build unit

package rri_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/registrar"
)

// chProvSample is the scenario snippet shown in the docs.
const chProvSample = `- name: chprov
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: chprov
    auth_info: "${authinfo2.AuthInfo}"
    holders: ["DENIC-1000002-HOLDER"]
    nameservers: ["ns1.example.net", "ns2.example.net"]
    dnskeys: ["257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"]
  expect:
    code: 1000
- name: transit
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: request
    disconnect: true
  expect:
    code: 1000`

func TestSampleChProv(t *testing.T) {
	var steps []struct {
		Op string `yaml:"op"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(chProvSample), &steps))
	require.Len(t, steps, 2)

	const key = "257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"

	t.Run("chprov with holders, nameservers and dnskey", func(t *testing.T) {
		sim := startSim(t, "denic-test")
		_ = ownerWithDomain(t, sim)
		oc := rawClient(t, sim, owner)

		b := adapterFor(t, sim, gainer, sim.AdminURL())
		mkHolder(t, b, gainer)
		res, err := b.TransferDomain(t.Context(), registrar.DomainTransferRequest{Name: domain, Op: "authinfo2"})
		require.NoError(t, err)
		_, err = b.TransferDomain(t.Context(), chprovReq(res.AuthInfo, key))
		require.NoError(t, err)

		assert.Equal(t, []string{key}, requireRegAcc(t, sim, gainer))
		info, err := rawClient(t, sim, gainer).SendQuery(newInfo(domain))
		require.NoError(t, err)
		require.True(t, info.IsSuccessful(), info.String())
		assert.Contains(t, info.String(), "DNSKEY: "+key)

		// The losing RegAcc is told about the provider change.
		q := queueRead(t, oc, "chprovauthinfo")
		assert.Equal(t, "chprovauthinfo", q.FirstField("Msgtype"))
	})

	t.Run("transit with disconnect then takeover", func(t *testing.T) {
		sim := startSim(t, "denic-test")
		a := ownerWithDomain(t, sim)
		_, err := a.TransferDomain(t.Context(), registrar.DomainTransferRequest{Name: domain, Op: "request", Disconnect: true})
		require.NoError(t, err)

		b := adapterFor(t, sim, gainer, sim.AdminURL())
		mkHolder(t, b, gainer)
		res, err := b.TransferDomain(t.Context(), registrar.DomainTransferRequest{Name: domain, Op: "authinfo2"})
		require.NoError(t, err)
		_, err = b.TransferDomain(t.Context(), chprovReq(res.AuthInfo))
		require.NoError(t, err)
		requireRegAcc(t, sim, gainer)
	})
}
