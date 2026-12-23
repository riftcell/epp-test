//go:build unit

package rri_test

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

// dnskeyKey builds a "<flags> <proto> 8 <base64>" key; the key material is fixed 128 bytes.
func dnskeyKey(flags, proto string) string {
	return flags + " " + proto + " 8 " + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 128)))
}

// domainQuery builds a CREATE/UPDATE/CHPROV query with optional dnskey values (go-rriclient has no typed support).
func domainQuery(action gorri.QueryAction, name string, holder gorri.DenicHandle, extra func(*gorri.QueryFieldList), keys ...string) *gorri.Query {
	fields := gorri.NewQueryFieldList()
	gorri.PutDomainToQueryFields(&fields, name)
	(&gorri.DomainData{HolderHandles: []gorri.DenicHandle{holder}, NameServers: okNS}).PutToQueryFields(&fields)
	for _, k := range keys {
		fields.Add("dnskey", k)
	}
	if extra != nil {
		extra(&fields)
	}
	return gorri.NewQuery(gorri.LatestVersion, action, fields, nil)
}

func TestOracleDnskey(t *testing.T) {
	srv := newSim(t)
	c := newClient(t, srv, accA)
	h := mkContact(t, c, accA, "P1", gorri.ContactTypePerson)
	key := dnskeyKey("257", "3")

	r := send(t, c, domainQuery(gorri.ActionCreate, "example.de", h, nil, key))
	requireOK(t, r)
	info := send(t, c, gorri.NewInfoDomainQuery("example.de"))
	requireOK(t, info)
	assert.Equal(t, []string{key}, info.Field("Dnskey"))

	// UPDATE without a dnskey removes it (wholesale replacement).
	requireOK(t, send(t, c, domainQuery(gorri.ActionUpdate, "example.de", h, nil)))
	info = send(t, c, gorri.NewInfoDomainQuery("example.de"))
	assert.Empty(t, info.Field("Dnskey"))

	// Invalid protocol is refused and leaves the domain unchanged.
	requireFail(t, send(t, c, domainQuery(gorri.ActionUpdate, "example.de", h, nil, dnskeyKey("257", "4"))), 66300068807)
	assert.Empty(t, send(t, c, gorri.NewInfoDomainQuery("example.de")).Field("Dnskey"))

	// Flags 256 (no SEP) is accepted with a warning.
	r = send(t, c, domainQuery(gorri.ActionUpdate, "example.de", h, nil, dnskeyKey("256", "3")))
	requireOK(t, r)
	assert.Contains(t, msgIDs(r), int64(46000108827))
}

func TestOracleVerificationInformation(t *testing.T) {
	seed := `
version: 1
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
        trustframework: de_denic
`
	srv := newSim(t, rrimock.WithSeedYAML([]byte(seed)))
	c := newClient(t, srv, accA)
	r := send(t, c, gorri.NewInfoHandleQuery(gorri.NewDenicHandle(accA, "P1")))
	requireOK(t, r)
	vi, err := r.ExtractVerificationInformation()
	require.NoError(t, err)
	require.Len(t, vi, 1)
	assert.Equal(t, "ref-1", vi[0].VerificationReference)
	assert.Equal(t, gorri.VerificationResultSuccess, vi[0].VerificationResult)
}

func TestOracleMetricsScrape(t *testing.T) {
	e := newAuthEnv(t)
	code := e.authInfo2(t, e.a)
	requireOK(t, e.chprov(t, e.b, code))

	req, err := http.NewRequest(http.MethodGet, e.srv.AdminURL()+"/metrics", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, string(body), `rri_mock_commands_total{action="chprov"`)
	assert.Contains(t, string(body), `rri_mock_commands_total{action="create-authinfo2"`)
}
