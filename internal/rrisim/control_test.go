//go:build unit

package rrisim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

func TestStateRoundTrip(t *testing.T) {
	r := setupDom(t, Policy{FailingDomains: []string{"bad.de"}})
	r.domains["example.de"].AuthInfo2 = &AuthInfo2{Code: "s3", Expires: r.Now().Add(time.Hour)}
	first, err := r.State()
	require.NoError(t, err)
	require.NotNil(t, first.Policy)
	assert.Empty(t, first.Domains[0].AuthInfo2.Code)
	b, err := seed.Marshal(first)
	require.NoError(t, err)
	parsed, err := seed.Parse("rt", b)
	require.NoError(t, err)
	r2 := newReg(t, Policy{})
	require.NoError(t, r2.ResetWithSeed(parsed))
	second, err := r2.State()
	require.NoError(t, err)
	assert.Equal(t, first, second)
}

func TestStateOmitsEmptyPolicy(t *testing.T) {
	st, err := newReg(t, Policy{}).State()
	require.NoError(t, err)
	assert.Nil(t, st.Policy)
	assert.False(t, st.Now.IsZero())
}

func TestResetRestoresBaseline(t *testing.T) {
	r := setupDom(t, Policy{})
	base, err := r.State()
	require.NoError(t, err)
	require.NoError(t, r.ResetWithSeed(base))
	require.Equal(t, "success", r.DomainCreate(create("other.de")).Result)
	require.Equal(t, "success", r.DomainDelete(upd("example.de")).Result)
	_, err = r.AdvanceBy("5d")
	require.NoError(t, err)
	require.NoError(t, r.Reset())
	got, err := r.State()
	require.NoError(t, err)
	assert.Equal(t, base, got)
}

func TestResetEmptyWithoutBaseline(t *testing.T) {
	r := setupDom(t, Policy{FailingDomains: []string{"x.de"}})
	start := r.Now()
	_, err := r.AdvanceBy("2d")
	require.NoError(t, err)
	require.NoError(t, r.SetPolicy(Policy{}))
	require.NoError(t, r.Reset())
	assert.Empty(t, r.domains)
	assert.Empty(t, r.contacts)
	assert.True(t, r.Now().Equal(start))
	assert.Equal(t, []string{"x.de"}, r.Policy().FailingDomains)
}

func TestSeedFailedDomainSettles(t *testing.T) {
	r := newReg(t, Policy{})
	now := r.Now()
	sd := &seed.Seed{Version: 1, Contacts: []seed.Contact{{Handle: "H-1", RegAcc: "DENIC-1", Type: "PERSON"}},
		Domains: []seed.Domain{{Name: "Fail.DE", RegAcc: "DENIC-1", Holders: []string{"H-1"},
			Status: "failed", FailedDeadline: now.Add(24 * time.Hour)}}}
	require.NoError(t, r.LoadSeed(sd))
	require.Contains(t, r.domains, "fail.de")
	assert.True(t, r.domains["fail.de"].Created.Equal(now))
	_, err := r.AdvanceBy("30d")
	require.NoError(t, err)
	assert.Empty(t, r.domains)
}

func TestSeedUnknownHandleUnchanged(t *testing.T) {
	r := setupDom(t, Policy{})
	err := r.LoadSeed(&seed.Seed{Version: 1, Domains: []seed.Domain{{Name: "a.de", RegAcc: "1", Holders: []string{"nope"}}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope")
	assert.Contains(t, r.domains, "example.de")
	assert.Error(t, r.LoadSeed(&seed.Seed{Version: 2}))
}

func TestSetPolicyAffectsNextCreate(t *testing.T) {
	r := setupDom(t, Policy{})
	require.NoError(t, r.SetPolicy(Policy{FailingDomains: []string{"Example.DE.", "later.de"}}))
	assert.Equal(t, StatusConnect, r.domains["example.de"].Status)
	assert.Equal(t, []string{"example.de", "later.de"}, r.Policy().FailingDomains)
	require.Equal(t, "success", r.DomainCreate(create("later.de")).Result)
	assert.Equal(t, StatusFailed, r.domains["later.de"].Status)
}

func TestCodesUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Codes {
		assert.False(t, seen[c.ID], "duplicate code %s", c.ID)
		seen[c.ID] = true
	}
}

const queueSeedYAML = `
version: 1
now: 2027-01-10T00:00:00Z
contacts:
  - {handle: H-1, regacc: "1", type: PERSON, name: A, verification: [{verifiedclaim: [email, name], verificationresult: success, verificationreference: r1, verificationtimestamp: 2027-01-01T00:00:00Z, verificationevidence: idcard, verificationmethod: auth, trustframework: de_denic}]}
domains:
  - {name: example.de, regacc: "1", holders: [H-1], transit: true, dnskey: ["257 3 8 AwEAAQAwEAAQAwEAAQAwEAAQ"]}
queues:
  "1":
    - {id: b, type: Expire, time: 2027-01-05T00:00:00Z, domain: example.de, ace: example.de, fields: [{k: Expire, v: x}]}
    - {id: a, type: domaindelete, time: 2027-01-04T00:00:00Z}
`

func TestStateRoundTripQueues(t *testing.T) {
	parsed, err := seed.Parse("q", []byte(queueSeedYAML))
	require.NoError(t, err)
	r := newReg(t, Policy{})
	require.NoError(t, r.LoadSeed(parsed))
	first, err := r.State()
	require.NoError(t, err)
	require.Len(t, first.Queues["1"], 2)
	assert.Equal(t, "a", first.Queues["1"][0].ID)
	assert.Equal(t, "expire", first.Queues["1"][1].Type)
	assert.True(t, first.Domains[0].Transit)
	require.Len(t, first.Contacts[0].Verification, 1)
	b, err := seed.Marshal(first)
	require.NoError(t, err)
	again, err := seed.Parse("rt", b)
	require.NoError(t, err)
	r2 := newReg(t, Policy{})
	require.NoError(t, r2.ResetWithSeed(again))
	second, err := r2.State()
	require.NoError(t, err)
	assert.Equal(t, first, second)

	// Reset restores baseline; clearing without baseline empties queues.
	r.mu.Lock()
	r.enqueueLocked("1", "expire", r.Now(), "x.de", "x.de")
	r.mu.Unlock()
	require.NoError(t, r.Reset())
	st, _ := r.State()
	assert.Len(t, st.Queues["1"], 2)
	r3 := newReg(t, Policy{})
	r3.mu.Lock()
	r3.enqueueLocked("1", "expire", r3.Now(), "x.de", "x.de")
	r3.mu.Unlock()
	require.NoError(t, r3.Reset())
	st, _ = r3.State()
	assert.Empty(t, st.Queues)
}

func TestStateOmitsNewFieldsWhenEmpty(t *testing.T) {
	r := setupDom(t, Policy{})
	st, err := r.State()
	require.NoError(t, err)
	b, err := seed.Marshal(st)
	require.NoError(t, err)
	for _, k := range []string{"queues", "dnskey", "transit", "verification"} {
		assert.NotContains(t, string(b), k)
	}
}
