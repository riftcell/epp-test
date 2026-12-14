//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func linkedFixture(t *testing.T, r *Registry, domain string, hosts ...string) {
	t.Helper()
	mustRegistrant(t, r, "regc1")
	for _, h := range hosts {
		if _, err := r.CreateHost("reg-a", HostCreate{Name: h}); err != nil {
			require.Equal(t, KindExists, storeErr(t, err).Kind)
		}
	}
	_, err := r.CreateContact("reg-a", goodContact("adm1"))
	if err != nil {
		require.Equal(t, KindExists, storeErr(t, err).Kind)
	}
	_, err = r.CreateDomain("reg-a", DomainCreate{
		Name: domain, Registrant: "regc1",
		Contacts: []DomainContact{{"tech", "adm1"}},
		NS:       hosts,
	})
	require.NoError(t, err)
}

func TestContactLinkedAndDelete(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("free1"))
	require.NoError(t, err)
	c, _, _ := r.InfoContact("reg-a", "free1", nil)
	assert.False(t, c.Linked)
	require.NoError(t, r.DeleteContact("reg-a", "free1"))

	linkedFixture(t, r, "b.example", "ns1.ext.net", "ns2.ext.net")
	c, _, _ = r.InfoContact("reg-a", "regc1", nil)
	assert.True(t, c.Linked)
	c, _, _ = r.InfoContact("reg-a", "adm1", nil)
	assert.True(t, c.Linked, "tech-only contact is linked")

	linkedFixture(t, r, "a.example", "ns1.ext.net", "ns2.ext.net")
	e := storeErr(t, r.DeleteContact("reg-a", "regc1"))
	assert.Equal(t, KindAssociation, e.Kind)
	assert.Equal(t, "a.example", e.Value)
	e = storeErr(t, r.DeleteContact("reg-a", "adm1"))
	assert.Equal(t, KindAssociation, e.Kind)

	assert.Equal(t, KindNotSponsor, storeErr(t, r.DeleteContact("reg-b", "regc1")).Kind)
}

func TestHostLinkedAndDelete(t *testing.T) {
	r := newReg(t, Options{})
	linkedFixture(t, r, "b.example", "ns1.ext.net", "ns2.ext.net")
	h, err := r.InfoHost("ns1.ext.net")
	require.NoError(t, err)
	assert.True(t, h.Linked)
	linkedFixture(t, r, "a.example", "ns1.ext.net", "ns2.ext.net")
	e := storeErr(t, r.DeleteHost("reg-a", "ns1.ext.net"))
	assert.Equal(t, KindAssociation, e.Kind)
	assert.Equal(t, "a.example", e.Value)

	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.ext.net", NewName: sp("ns9.ext.net")})
	require.NoError(t, err)
	h, err = r.InfoHost("ns9.ext.net")
	require.NoError(t, err)
	assert.True(t, h.Linked)
	assert.Equal(t, KindAssociation, storeErr(t, r.DeleteHost("reg-a", "ns9.ext.net")).Kind)

	_, err = r.CreateHost("reg-a", HostCreate{Name: "free.ext.net"})
	require.NoError(t, err)
	h, _ = r.InfoHost("free.ext.net")
	assert.False(t, h.Linked)
	require.NoError(t, r.DeleteHost("reg-a", "free.ext.net"))
	assert.Equal(t, KindNotSponsor, storeErr(t, r.DeleteHost("reg-b", "ns9.ext.net")).Kind)
}

func TestLinkedNotClientSettable(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("c-1"))
	require.NoError(t, err)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", AddStatus: []string{"linked"}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.ext.net"})
	require.NoError(t, err)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.ext.net", RemStatus: []string{"linked"}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)
}

func TestContactProhibitions(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("c-1"))
	require.NoError(t, err)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", AddStatus: []string{"clientUpdateProhibited", "clientDeleteProhibited"}})
	require.NoError(t, err)

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", Chg: &ContactChange{Email: sp("n@x.example")}})
	e := storeErr(t, err)
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "clientUpdateProhibited", e.Value)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", RemStatus: []string{"clientDeleteProhibited"}})
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)

	e = storeErr(t, r.DeleteContact("reg-a", "c-1"))
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "clientDeleteProhibited", e.Value)

	c, err := r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", RemStatus: []string{"clientUpdateProhibited"}, Chg: &ContactChange{Email: sp("n@x.example")}})
	require.NoError(t, err)
	assert.Equal(t, "n@x.example", c.Email)
	assert.Equal(t, []string{"clientDeleteProhibited"}, c.Statuses)

	// prohibition is checked before association
	linkedFixture(t, r, "a.example")
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "regc1", AddStatus: []string{"clientDeleteProhibited"}})
	require.NoError(t, err)
	assert.Equal(t, KindProhibited, storeErr(t, r.DeleteContact("reg-a", "regc1")).Kind)
}

func TestHostProhibitions(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.ext.net"})
	require.NoError(t, err)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.ext.net", AddStatus: []string{"clientUpdateProhibited", "clientDeleteProhibited"}})
	require.NoError(t, err)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.ext.net", NewName: sp("ns2.ext.net")})
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	assert.Equal(t, KindProhibited, storeErr(t, r.DeleteHost("reg-a", "ns1.ext.net")).Kind)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.ext.net", RemStatus: []string{"clientUpdateProhibited"}, NewName: sp("ns2.ext.net")})
	require.NoError(t, err)
}
