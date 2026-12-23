//go:build unit

package rri_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

// dnskeySample is the Go fragment shown in the docs (go-rriclient has no typed DNSKEY field);
// domainQuery below performs exactly this call.
const dnskeySample = `fields.Add("dnskey", key) // go-rriclient v1.26.0 has no typed DNSKEY field`

// dnskeyKey builds a "<flags> <proto> 8 <base64>" key with fixed 128 byte key material.
func dnskeyKey(flags, proto string) string {
	return flags + " " + proto + " 8 " + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 128)))
}

// domainQuery builds a CREATE/UPDATE query with optional dnskey values.
func domainQuery(action gorri.QueryAction, name string, holder gorri.DenicHandle, keys ...string) *gorri.Query {
	fields := gorri.NewQueryFieldList()
	gorri.PutDomainToQueryFields(&fields, name)
	(&gorri.DomainData{HolderHandles: []gorri.DenicHandle{holder}, NameServers: nameservers}).PutToQueryFields(&fields)
	for _, key := range keys {
		fields.Add("dnskey", key) // go-rriclient v1.26.0 has no typed DNSKEY field
	}
	return gorri.NewQuery(gorri.LatestVersion, action, fields, nil)
}

func mkPerson(t *testing.T, c *gorri.Client, regAcc int, code string) gorri.DenicHandle {
	t.Helper()
	h := gorri.NewDenicHandle(regAcc, code)
	requireOK(t, send(t, c, gorri.NewCreateContactQuery(h, gorri.ContactData{
		Type: gorri.ContactTypePerson, Name: "Max Mustermann", Address: "Street 1", PostalCode: "12345",
		City: "Berlin", CountryCode: "DE", EMail: []string{"test@example.de"},
	})))
	return h
}

func TestSampleDnskey(t *testing.T) {
	// The doc fragment must be the call domainQuery really makes.
	src, err := os.ReadFile("dnskey_nis2_metrics_test.go")
	require.NoError(t, err)
	assert.Contains(t, string(src), "\t\t"+dnskeySample+"\n")

	sim := startSimWith(t)
	c := rawClient(t, sim, owner)
	h := mkPerson(t, c, 1000001, "P1")
	key := dnskeyKey("257", "3")

	requireOK(t, send(t, c, domainQuery(gorri.ActionCreate, "example.de", h, key)))
	info := send(t, c, gorri.NewInfoDomainQuery("example.de"))
	requireOK(t, info)
	assert.Equal(t, []string{key}, info.Field("Dnskey"))

	// UPDATE without a key removes it (wholesale replacement).
	requireOK(t, send(t, c, domainQuery(gorri.ActionUpdate, "example.de", h)))
	assert.Empty(t, send(t, c, gorri.NewInfoDomainQuery("example.de")).Field("Dnskey"))

	// Invalid protocol is refused and leaves the domain unchanged.
	requireFail(t, send(t, c, domainQuery(gorri.ActionUpdate, "example.de", h, dnskeyKey("257", "4"))), 66300068807)
	assert.Empty(t, send(t, c, gorri.NewInfoDomainQuery("example.de")).Field("Dnskey"))

	// Flags 256 (no SEP) is accepted with a warning.
	r := send(t, c, domainQuery(gorri.ActionUpdate, "example.de", h, dnskeyKey("256", "3")))
	requireOK(t, r)
	assert.Contains(t, msgIDs(r), int64(46000108827))
}

// verificationSeedSample is the seed snippet shown in the docs.
const verificationSeedSample = `version: 1
now: 2026-01-01T00:00:00Z
contacts:
  - handle: DENIC-1000042-P1
    regacc: DENIC-1000042
    type: PERSON
    name: Alice
    address: [Street 1]
    postalcode: "12345"
    city: Berlin
    countrycode: DE
    email: [a@example.net]
    verification:
      - verifiedclaim: [email, name]
        verificationresult: success
        verificationreference: ref-1
        verificationtimestamp: 2025-12-01T10:00:00Z
        verificationevidence: idcard
        verificationmethod: electronic_document
        trustframework: de_denic`

// TestSampleVerification: the verification blocks are seed-only; their INFO placement is an assumption.
func TestSampleVerification(t *testing.T) {
	sim := startSimWith(t, rrimock.WithSeedYAML([]byte(verificationSeedSample)))
	c := rawClient(t, sim, "DENIC-1000042")
	r := send(t, c, gorri.NewInfoHandleQuery(gorri.NewDenicHandle(1000042, "P1")))
	requireOK(t, r)
	vi, err := r.ExtractVerificationInformation()
	require.NoError(t, err)
	require.Len(t, vi, 1)
	assert.Equal(t, "ref-1", vi[0].VerificationReference)
	assert.Equal(t, gorri.VerificationResultSuccess, vi[0].VerificationResult)
}

func TestSampleMetrics(t *testing.T) {
	const token = "sample-token"
	sim := startSimWith(t, rrimock.WithAdmin(token))
	a := rawClient(t, sim, owner)
	b := rawClient(t, sim, gainer)
	ha := mkPerson(t, a, 1000001, "P1")
	hb := mkPerson(t, b, 1000002, "P1")
	requireOK(t, send(t, a, gorri.NewCreateDomainQuery(domain, gorri.DomainData{HolderHandles: []gorri.DenicHandle{ha}, NameServers: nameservers})))

	requireOK(t, send(t, b, gorri.NewCreateAuthInfo2Query(domain)))
	ai, err := adminclient.New(sim.AdminURL(), token).RRIAuthInfo2(context.Background(), domain)
	require.NoError(t, err)
	requireOK(t, send(t, b, gorri.NewChangeProviderQuery(domain, ai.Code, gorri.DomainData{HolderHandles: []gorri.DenicHandle{hb}, NameServers: nameservers})))

	get := func(auth string) (int, string) {
		req, err := http.NewRequest(http.MethodGet, sim.AdminURL()+"/metrics", nil)
		require.NoError(t, err)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, string(body)
	}
	status, body := get("Bearer " + token)
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `rri_mock_commands_total{action="chprov"`)
	assert.Contains(t, body, `rri_mock_commands_total{action="create-authinfo2"`)

	status, _ = get("")
	assert.Equal(t, http.StatusUnauthorized, status)
}
