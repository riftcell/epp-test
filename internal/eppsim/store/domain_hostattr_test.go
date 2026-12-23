//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func attrIn(name string, addrs ...string) HostAttrInput {
	in := HostAttrInput{Name: name}
	for _, a := range addrs {
		in.Addrs = append(in.Addrs, HostAddrInput{Value: a})
	}
	return in
}

func attrReg(t *testing.T, on bool) *Registry {
	t.Helper()
	r := newReg(t, Options{HostAttr: on})
	mustRegistrant(t, r, "regc1")
	return r
}

func createAttr(r *Registry, name string, ns ...HostAttrInput) (DomainView, error) {
	return r.CreateDomain("reg-a", DomainCreate{Name: name, Registrant: "regc1", HostAttr: true, NSAttr: ns})
}

func attrKind(t *testing.T, err error) Kind {
	t.Helper()
	require.Error(t, err)
	return storeErr(t, err).Kind
}

func TestHostAttrCreate(t *testing.T) {
	r := attrReg(t, true)
	v, err := createAttr(r, "example.com", attrIn("ns2.other.net"), attrIn("ns1.other.net"))
	require.NoError(t, err)
	require.Len(t, v.NSAttr, 2)
	assert.Equal(t, "ns1.other.net", v.NSAttr[0].Name)
	assert.NotContains(t, v.Statuses, "inactive")
	assert.Empty(t, v.NS)

	// one name alone fails the count
	assert.Equal(t, KindPolicy, attrKind(t, func() error { _, e := createAttr(r, "one.com", attrIn("ns1.other.net")); return e }()))
	require.NoError(t, r.CheckInvariants())
}

func TestHostAttrGlue(t *testing.T) {
	r := attrReg(t, true)
	_, err := createAttr(r, "example.at", attrIn("ns1.example.at"), attrIn("ns2.other.net"))
	assert.Equal(t, KindPolicy, attrKind(t, err))
	v, err := createAttr(r, "example.at", attrIn("ns1.example.at", "192.0.2.1"), attrIn("ns2.other.net"))
	require.NoError(t, err)
	assert.Equal(t, []HostAddrView{{IP: "v4", Value: "192.0.2.1"}}, v.NSAttr[0].Addrs)
}

func TestHostAttrMixedCreate(t *testing.T) {
	r := attrReg(t, true)
	_, err := r.CreateDomain("reg-a", DomainCreate{
		Name: "mix.com", Registrant: "regc1", HostAttr: true, NS: []string{"ns1.x.net"}, NSAttr: []HostAttrInput{attrIn("ns2.x.net")},
	})
	assert.Equal(t, KindPolicy, attrKind(t, err))
}

func TestHostAttrUpdate(t *testing.T) {
	r := attrReg(t, true)
	_, err := createAttr(r, "example.com", attrIn("ns1.other.net"), attrIn("ns2.other.net"))
	require.NoError(t, err)
	up := func(in DomainUpdate) (DomainView, error) {
		in.Name, in.HostAttr = "example.com", true
		return r.UpdateDomain("reg-a", in)
	}
	_, err = up(DomainUpdate{AddAttr: []HostAttrInput{attrIn("ns1.other.net")}})
	assert.Equal(t, KindPolicy, attrKind(t, err))
	_, err = up(DomainUpdate{RemAttr: []string{"nope.other.net"}})
	assert.Equal(t, KindNotFound, attrKind(t, err))

	v, err := up(DomainUpdate{AddAttr: []HostAttrInput{attrIn("ns3.other.net", "192.0.2.3")}})
	require.NoError(t, err)
	assert.Len(t, v.NSAttr, 3)
	v, err = up(DomainUpdate{RemAttr: []string{"NS3.other.net"}})
	require.NoError(t, err)
	assert.Len(t, v.NSAttr, 2)
	require.NoError(t, r.CheckInvariants())

	// remove all attr names then add hostObj in one update
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.ext.org"})
	require.NoError(t, err)
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns2.ext.org"})
	require.NoError(t, err)
	v, err = r.UpdateDomain("reg-a", DomainUpdate{
		Name: "example.com", HostAttr: true, RemAttr: []string{"ns1.other.net", "ns2.other.net"}, AddNS: []string{"ns1.ext.org", "ns2.ext.org"},
	})
	require.NoError(t, err)
	assert.Empty(t, v.NSAttr)
	assert.Equal(t, []string{"ns1.ext.org", "ns2.ext.org"}, v.NS)

	// adding attr to a hostObj domain is mixed
	_, err = up(DomainUpdate{AddAttr: []HostAttrInput{attrIn("ns9.other.net")}})
	assert.Equal(t, KindPolicy, attrKind(t, err))
	require.NoError(t, r.CheckInvariants())
}

func TestHostAttrOff(t *testing.T) {
	r := attrReg(t, false)
	_, err := createAttr(r, "example.com", attrIn("ns1.other.net"), attrIn("ns2.other.net"))
	e := storeErr(t, err)
	assert.Equal(t, KindUnimplemented, e.Kind)
	assert.Equal(t, "hostAttr is not supported; create the host and use hostObj", e.Reason)
	mustDomain(t, r, "reg-a", "plain.com")
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "plain.com", HostAttr: true, AddAttr: []HostAttrInput{attrIn("ns1.other.net")}})
	assert.Equal(t, KindUnimplemented, storeErr(t, err).Kind)
}

func TestHostAttrSnapshotLoad(t *testing.T) {
	r := attrReg(t, true)
	v6 := attrIn("ns1.example.com")
	v6.Addrs = []HostAddrInput{{IP: "v6", Value: "2001:db8::1"}}
	_, err := createAttr(r, "example.com", v6, attrIn("ns2.other.net"))
	require.NoError(t, err)
	s := r.Snapshot()
	r2 := newReg(t, Options{HostAttr: true})
	require.NoError(t, r2.Load(s))
	v, _, err := r2.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	require.Len(t, v.NSAttr, 2)
	assert.Equal(t, HostAddrView{IP: "v6", Value: "2001:db8::1"}, v.NSAttr[0].Addrs[0])

	r3 := newReg(t, Options{})
	err = r3.Load(s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires host attr mode")
}

func TestCloneDomainDeepCopiesNSAttr(t *testing.T) {
	d := &Domain{NSAttr: []HostAttr{{Name: "ns1.x.net", Addrs: nil}}}
	c := cloneDomain(d)
	c.NSAttr[0].Name = "changed"
	assert.Equal(t, "ns1.x.net", d.NSAttr[0].Name)
}
