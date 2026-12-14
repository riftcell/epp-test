//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dsReg(t *testing.T, maxDS int) *Registry {
	t.Helper()
	r := newReg(t, Options{MaxDSRecords: maxDS})
	mustRegistrant(t, r, "regc1")
	return r
}

func ptr(s string) *string { return &s }

func TestCreateDomainDS(t *testing.T) {
	r := dsReg(t, 8)
	v, err := r.CreateDomain("reg-a", DomainCreate{
		Name: "ds.com", Registrant: "regc1", DS: []DSInput{dsIn("1"), dsIn("2")}, MaxSigLife: ptr("604800"),
	})
	require.NoError(t, err)
	assert.Equal(t, []DSRecord{dsRec(1), dsRec(2)}, v.DS)
	assert.Equal(t, 604800, v.MaxSigLife)
	require.NoError(t, r.CheckInvariants())

	// clone isolation
	v.DS[0].KeyTag = 999
	iv, _, err := r.InfoDomain("reg-a", "ds.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, 1, iv.DS[0].KeyTag)

	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "k.com", Registrant: "regc1", KeyData: true})
	k, val := dsErr(t, err)
	assert.Equal(t, KindUnimplemented, k)
	assert.Equal(t, "secDNS:keyData", val)

	many := make([]DSInput, 9)
	for i := range many {
		many[i] = dsIn(string(rune('1' + i)))
	}
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "m.com", Registrant: "regc1", DS: many})
	k, _ = dsErr(t, err)
	assert.Equal(t, KindPolicy, k)

	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "d.com", Registrant: "regc1", DS: []DSInput{dsIn("1"), dsIn("1")}})
	k, _ = dsErr(t, err)
	assert.Equal(t, KindPolicy, k)

	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "s.com", Registrant: "regc1", MaxSigLife: ptr("60")})
	k, val = dsErr(t, err)
	assert.Equal(t, KindPolicy, k)
	assert.Equal(t, "secDNS:maxSigLife", val)
}

func TestUpdateDomainDS(t *testing.T) {
	r := dsReg(t, 8)
	_, err := r.CreateDomain("reg-a", DomainCreate{
		Name: "ds.com", Registrant: "regc1", DS: []DSInput{dsIn("1"), dsIn("2")}, MaxSigLife: ptr("604800"),
	})
	require.NoError(t, err)

	v, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{Add: []DSInput{dsIn("3")}}})
	require.NoError(t, err)
	assert.Equal(t, []DSRecord{dsRec(1), dsRec(2), dsRec(3)}, v.DS)
	assert.Equal(t, "reg-a", v.UpID)

	_, err = r.UpdateDomain("reg-b", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{Add: []DSInput{dsIn("4")}}})
	k, _ := dsErr(t, err)
	assert.Equal(t, KindNotSponsor, k)

	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{Add: []DSInput{dsIn("4")}}, Urgent: true})
	k, val := dsErr(t, err)
	assert.Equal(t, KindUnimplemented, k)
	assert.Equal(t, "secDNS:update", val)

	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{Add: []DSInput{dsIn("4")}}, KeyData: true})
	k, val = dsErr(t, err)
	assert.Equal(t, KindUnimplemented, k)
	assert.Equal(t, "secDNS:keyData", val)

	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{}})
	k, val = dsErr(t, err)
	assert.Equal(t, KindMissing, k)
	assert.Equal(t, "secDNS:update", val)

	// atomic: DS add valid but domain-level rule fails
	_, err = r.UpdateDomain("reg-a", DomainUpdate{
		Name: "ds.com", SecDNS: &DSChange{Add: []DSInput{dsIn("4")}}, Registrant: ptr("nope"),
	})
	require.Error(t, err)
	iv, _, err := r.InfoDomain("reg-a", "ds.com", nil, "")
	require.NoError(t, err)
	assert.Len(t, iv.DS, 3)

	// prohibited
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", AddStatus: []string{"clientUpdateProhibited"}})
	require.NoError(t, err)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{Add: []DSInput{dsIn("4")}}})
	k, _ = dsErr(t, err)
	assert.Equal(t, KindProhibited, k)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", RemStatus: []string{"clientUpdateProhibited"}})
	require.NoError(t, err)

	// maxSigLife chg and rem all
	v, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{MaxSigLife: ptr("86400")}})
	require.NoError(t, err)
	assert.Equal(t, 86400, v.MaxSigLife)
	v, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{RemAll: true}})
	require.NoError(t, err)
	assert.Empty(t, v.DS)
	assert.Zero(t, v.MaxSigLife)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "ds.com", SecDNS: &DSChange{MaxSigLife: ptr("86400")}})
	k, val = dsErr(t, err)
	assert.Equal(t, KindPolicy, k)
	assert.Equal(t, "secDNS:maxSigLife", val)
	require.NoError(t, r.CheckInvariants())
}
