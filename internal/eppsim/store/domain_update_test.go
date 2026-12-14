//go:build unit

package store

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func updFixture(t *testing.T, o Options) *Registry {
	t.Helper()
	r := newReg(t, o)
	mustRegistrant(t, r, "regc1")
	for _, id := range []string{"adm1", "new1"} {
		_, err := r.CreateContact("reg-a", goodContact(id))
		require.NoError(t, err)
	}
	for _, h := range []string{"ns1.ext.net", "ns2.ext.net", "ns3.ext.net"} {
		_, err := r.CreateHost("reg-a", HostCreate{Name: h})
		require.NoError(t, err)
	}
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", NS: []string{"ns1.ext.net", "ns2.ext.net"}})
	require.NoError(t, err)
	return r
}

func upd(r *Registry, in DomainUpdate) (DomainView, error) {
	in.Name = "example.com"
	return r.UpdateDomain("reg-a", in)
}

func TestUpdateDomainBasics(t *testing.T) {
	r := updFixture(t, Options{})
	_, err := r.UpdateDomain("reg-b", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "nope.com", AddStatus: []string{"clientHold"}})
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	_, err = upd(r, DomainUpdate{})
	e := storeErr(t, err)
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "domain:chg", e.Value)
	_, err = upd(r, DomainUpdate{HostAttr: true})
	assert.Equal(t, KindUnimplemented, storeErr(t, err).Kind)

	r.clock.Advance(time.Hour)
	v, err := upd(r, DomainUpdate{AddNS: []string{"NS3.ext.net"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"ns1.ext.net", "ns2.ext.net", "ns3.ext.net"}, v.NS)
	assert.Equal(t, "reg-a", v.UpID)
	assert.Equal(t, r.clock.Now(), v.UpDate)
	v, err = upd(r, DomainUpdate{RemNS: []string{"ns2.ext.net"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"ns1.ext.net", "ns3.ext.net"}, v.NS)

	before, _, _ := r.InfoDomain("reg-a", "example.com", nil, "")
	_, err = upd(r, DomainUpdate{RemNS: []string{"ns1.ext.net"}})
	e = storeErr(t, err)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "domain:ns", e.Value)
	after, _, _ := r.InfoDomain("reg-a", "example.com", nil, "")
	assert.Equal(t, before, after)

	v, err = upd(r, DomainUpdate{RemNS: []string{"ns1.ext.net", "ns3.ext.net"}})
	require.NoError(t, err)
	assert.Contains(t, v.Statuses, "inactive")
}

func TestUpdateDomainNSErrors(t *testing.T) {
	r := updFixture(t, Options{})
	kind := func(in DomainUpdate) *Error {
		_, err := upd(r, in)
		return storeErr(t, err)
	}
	e := kind(DomainUpdate{AddNS: []string{"ns1.ext.net"}})
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "ns1.ext.net", e.Value)
	assert.Equal(t, KindPolicy, kind(DomainUpdate{RemNS: []string{"ns3.ext.net"}}).Kind)
	e = kind(DomainUpdate{AddNS: []string{"ghost.ext.net"}})
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "ghost.ext.net", e.Value)
	assert.Equal(t, KindPolicy, kind(DomainUpdate{AddNS: []string{"ns3.ext.net", "ns3.ext.net"}}).Kind)
}

func TestUpdateDomainContactsAndChg(t *testing.T) {
	r := updFixture(t, Options{})
	kind := func(in DomainUpdate) *Error {
		_, err := upd(r, in)
		return storeErr(t, err)
	}
	v, err := upd(r, DomainUpdate{AddContacts: []DomainContact{{"admin", "adm1"}}})
	require.NoError(t, err)
	assert.Equal(t, []DomainContact{{"admin", "adm1"}}, v.Contacts)
	assert.Equal(t, KindPolicy, kind(DomainUpdate{AddContacts: []DomainContact{{"admin", "adm1"}}}).Kind)
	assert.Equal(t, KindPolicy, kind(DomainUpdate{RemContacts: []DomainContact{{"admin", "ghost"}}}).Kind)
	e := kind(DomainUpdate{AddContacts: []DomainContact{{"admin", "ghost"}}})
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "ghost", e.Value)
	assert.Equal(t, KindSyntax, kind(DomainUpdate{AddContacts: []DomainContact{{"owner", "adm1"}}}).Kind)

	s := func(v string) *string { return &v }
	_, err = upd(r, DomainUpdate{Registrant: s("new1")})
	require.NoError(t, err)
	assert.NotContains(t, r.contactRefs["regc1"], "example.com")
	assert.Contains(t, r.contactRefs["new1"], "example.com")
	assert.Equal(t, KindNotFound, kind(DomainUpdate{Registrant: s("nobody")}).Kind)
	e = kind(DomainUpdate{Registrant: s("")})
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "domain:registrant", e.Value)
	e = kind(DomainUpdate{AuthInfo: s("")})
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "domain:authInfo", e.Value)
	_, err = upd(r, DomainUpdate{AuthInfo: s("new-pw")})
	require.NoError(t, err)
	_, withAuth, err := r.InfoDomain("reg-b", "example.com", s("new-pw"), "")
	require.NoError(t, err)
	assert.True(t, withAuth)
}

func TestUpdateDomainStatusesAndProhibitions(t *testing.T) {
	r := updFixture(t, Options{})
	kind := func(in DomainUpdate) *Error {
		_, err := upd(r, in)
		return storeErr(t, err)
	}
	v, err := upd(r, DomainUpdate{AddStatus: []string{"clientHold"}})
	require.NoError(t, err)
	assert.Contains(t, v.Statuses, "clientHold")
	for _, s := range []string{"serverHold", "ok", "inactive", "linked", "pendingDelete"} {
		assert.Equal(t, KindPolicy, kind(DomainUpdate{AddStatus: []string{s}}).Kind, s)
	}
	_, err = upd(r, DomainUpdate{AddStatus: []string{"clientUpdateProhibited"}})
	require.NoError(t, err)
	assert.Equal(t, KindProhibited, kind(DomainUpdate{AddNS: []string{"ns3.ext.net"}}).Kind)
	assert.Equal(t, KindProhibited, kind(DomainUpdate{RemStatus: []string{"clientHold"}}).Kind)
	v, err = upd(r, DomainUpdate{RemStatus: []string{"clientUpdateProhibited"}, AddNS: []string{"ns3.ext.net"}})
	require.NoError(t, err)
	assert.Len(t, v.NS, 3)
	assert.NotContains(t, v.Statuses, "clientUpdateProhibited")

	_, err = upd(r, DomainUpdate{AddStatus: []string{"clientUpdateProhibited"}})
	require.NoError(t, err)
	r.domains["example.com"].Statuses = append(r.domains["example.com"].Statuses, "serverUpdateProhibited")
	e := kind(DomainUpdate{RemStatus: []string{"clientUpdateProhibited"}})
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "serverUpdateProhibited", e.Value)
}

func TestUpdateDomainAtomicOnFailure(t *testing.T) {
	r := updFixture(t, Options{})
	ptr := r.domains["example.com"]
	view := r.view(ptr)
	cRefs := maps.Clone(r.contactRefs)
	hRefs := maps.Clone(r.hostRefs)
	// valid add followed by a failing step (unknown contact) must change nothing
	_, err := upd(r, DomainUpdate{AddNS: []string{"ns3.ext.net"}, AddStatus: []string{"clientHold"}, AddContacts: []DomainContact{{"admin", "ghost"}}})
	require.Error(t, err)
	assert.Same(t, ptr, r.domains["example.com"])
	assert.Equal(t, view, r.view(r.domains["example.com"]))
	assert.Equal(t, cRefs, r.contactRefs)
	assert.Equal(t, hRefs, r.hostRefs)
	// failing on the resulting NS count
	_, err = upd(r, DomainUpdate{RemNS: []string{"ns1.ext.net"}, AddStatus: []string{"clientHold"}})
	require.Error(t, err)
	assert.Same(t, ptr, r.domains["example.com"])
	assert.Equal(t, view, r.view(r.domains["example.com"]))
}
