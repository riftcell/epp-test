//go:build unit

package rrisim

import (
	"strings"
	"testing"
	"time"

	"github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

const verifSeed = `
version: 1
contacts:
  - handle: DENIC-1000042-P1
    regacc: DENIC-1000042
    type: PERSON
    name: Alice
    countrycode: DE
    email: [a@example.net]
    verification:
      - verifiedclaim: [email, name]
        verificationresult: success
        verificationreference: ref-1
        verificationtimestamp: 2027-01-02T03:04:05+02:00
        verificationevidence: idcard
        verificationmethod: electronic_document
        trustframework: de_denic
  - {handle: DENIC-1000042-P2, regacc: DENIC-1000042, type: PERSON, name: Bob}
domains:
  - {name: example.de, regacc: DENIC-1000042, holders: [DENIC-1000042-P1], nservers: [{host: ns1.example.net}, {host: ns2.example.net}]}
`

func verifReg(t *testing.T, y string) *Registry {
	t.Helper()
	sd, err := seed.Parse("v", []byte(y))
	require.NoError(t, err)
	r := newReg(t, Policy{})
	require.NoError(t, r.LoadSeed(sd))
	return r
}

func TestVerificationRenderedInContactInfo(t *testing.T) {
	r := verifReg(t, verifSeed)
	resp := r.ContactInfo(mkReq(acc, "handle", "DENIC-1000042-P1"))
	out := string(resp.Render("s1"))
	assert.Contains(t, out, "\n[VerificationInformation]\n")
	assert.Contains(t, out, "verificationtimestamp: 2027-01-02T01:04:05+00:00\n")

	parsed, err := rri.ParseResponse(out)
	require.NoError(t, err)
	vi, err := parsed.ExtractVerificationInformation()
	require.NoError(t, err)
	require.Len(t, vi, 1)
	assert.Equal(t, "ref-1", vi[0].VerificationReference)
	assert.Equal(t, rri.VerificationResultSuccess, vi[0].VerificationResult)
	assert.Equal(t, rri.VerificationMethodEDoc, vi[0].VerificationMethod)
	assert.Equal(t, rri.VerificationEvidenceIDCard, vi[0].VerificationEvidence)
	assert.Equal(t, []rri.VerificationClaim{rri.VerificationClaimEMail, rri.VerificationClaimName}, vi[0].VerifiedClaim)
	assert.True(t, vi[0].VerificationTimestamp.Equal(time.Date(2027, 1, 2, 1, 4, 5, 0, time.UTC)))

	// foreign view and contacts without verification are unchanged
	assert.NotContains(t, string(r.ContactInfo(mkReq("DENIC-9", "handle", "DENIC-1000042-P1")).Render("")), "VerificationInformation")
	assert.Empty(t, r.ContactInfo(mkReq(acc, "handle", "DENIC-1000042-P2")).Blocks)

	// domain INFO sponsor view carries the block after the holder
	dr := r.DomainInfo(mkReq(acc, "domain", "example.de"))
	require.GreaterOrEqual(t, len(dr.Blocks), 2)
	assert.Equal(t, "Holder", dr.Blocks[0].Header)
	assert.Equal(t, "VerificationInformation", dr.Blocks[1].Header)
}

func TestVerificationSeedRoundTrip(t *testing.T) {
	r := verifReg(t, verifSeed)
	st, err := r.State()
	require.NoError(t, err)
	var v *seed.Verification
	for _, c := range st.Contacts {
		if c.Handle == "DENIC-1000042-P1" {
			require.Len(t, c.Verification, 1)
			v = &c.Verification[0]
		}
	}
	require.NotNil(t, v)
	assert.Equal(t, "ref-1", v.VerificationReference)
	assert.True(t, v.VerificationTimestamp.Equal(time.Date(2027, 1, 2, 1, 4, 5, 0, time.UTC)))
	// static: advancing the clock changes nothing
	r.cfg.Clock.Advance(1000 * time.Hour)
	st2, err := r.State()
	require.NoError(t, err)
	assert.Equal(t, st.Contacts, st2.Contacts)
}

func TestVerificationSeedInvalid(t *testing.T) {
	for name, repl := range map[string][2]string{
		"missing reference": {"        verificationreference: ref-1\n", ""},
		"bad claim":         {"[email, name]", "[phone]"},
		"bad result":        {"verificationresult: success", "verificationresult: maybe"},
		"bad evidence":      {"verificationevidence: idcard", "verificationevidence: selfie"},
		"bad method":        {"verificationmethod: electronic_document", "verificationmethod: telepathy"},
		"bad framework":     {"trustframework: de_denic", "trustframework: other"},
		"bad timestamp":     {"verificationtimestamp: 2027-01-02T03:04:05+02:00\n", "verificationtimestamp: nope\n"},
		"missing timestamp": {"        verificationtimestamp: 2027-01-02T03:04:05+02:00\n", ""},
	} {
		y := strings.Replace(verifSeed, repl[0], repl[1], 1)
		require.NotEqual(t, verifSeed, y, name)
		_, err := seed.Parse("v", []byte(y))
		assert.Error(t, err, name)
	}
}
