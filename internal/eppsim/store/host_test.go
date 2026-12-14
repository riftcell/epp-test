//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

func newHostReg(t *testing.T, served ...string) *Registry {
	t.Helper()
	r := New(Options{Clock: simtime.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Seed: 1, ServedTLDs: served})
	mustRegistrant(t, r, "regc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1"})
	require.NoError(t, err)
	return r
}

func v4(s string) HostAddrInput { return HostAddrInput{Value: s} }
func v6(s string) HostAddrInput { return HostAddrInput{IP: "v6", Value: s} }

func addrStrings(h Host) []string {
	var out []string
	for _, a := range h.Addrs {
		out = append(out, a.String())
	}
	return out
}

func TestHostGlueTable(t *testing.T) {
	r := newHostReg(t)
	h, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)
	assert.Equal(t, "H1-MOCK", h.ROID)

	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns2.example.com"})
	e := storeErr(t, err)
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "host:addr", e.Value)

	_, err = r.CreateHost("reg-b", HostCreate{Name: "ns3.example.com", Addrs: []HostAddrInput{v4("192.0.2.3")}})
	e = storeErr(t, err)
	assert.Equal(t, KindNotSponsor, e.Kind)
	assert.Equal(t, "example.com", e.Value)

	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.other.com"})
	e = storeErr(t, err)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "other.com", e.Value)

	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.foo.net"})
	require.NoError(t, err)

	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns2.foo.net", Addrs: []HostAddrInput{v4("192.0.2.2")}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)

	r2 := newHostReg(t, "net")
	_, err = r2.CreateHost("reg-a", HostCreate{Name: "ns3.bar.net"})
	e = storeErr(t, err)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "bar.net", e.Value)
}

func TestHostAddresses(t *testing.T) {
	r := newHostReg(t)
	bad := []HostAddrInput{
		{IP: "v6", Value: "192.0.2.1"},
		v6("::ffff:192.0.2.1"),
		v6("fe80::1%eth0"),
		v4("999.1.1.1"),
		v4("2001:db8::1"),
		{IP: "v5", Value: "192.0.2.1"},
	}
	for _, a := range bad {
		_, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{a}})
		assert.Equal(t, KindSyntax, storeErr(t, err).Kind, a.Value)
	}
	_, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v4("192.0.2.1"), v4("192.0.2.1")}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)

	h, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v6("2001:DB8::1"), v4("192.0.2.9"), v4("192.0.2.1")}})
	require.NoError(t, err)
	assert.Equal(t, []string{"192.0.2.1", "192.0.2.9", "2001:db8::1"}, addrStrings(h))
}

func TestHostNormalisation(t *testing.T) {
	r := newHostReg(t)
	_, err := r.CreateHost("reg-a", HostCreate{Name: "NS1.Example.COM", Addrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)
	h, err := r.InfoHost("ns1.example.com")
	require.NoError(t, err)
	assert.Equal(t, "ns1.example.com", h.Name)

	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "bücher.example", Registrant: "regc1"})
	require.NoError(t, err)
	u, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.bücher.example", Addrs: []HostAddrInput{v4("192.0.2.5")}})
	require.NoError(t, err)
	a, err := r.InfoHost("ns1.xn--bcher-kva.example")
	require.NoError(t, err)
	assert.Equal(t, u.ROID, a.ROID)
}

func TestHostUpdate(t *testing.T) {
	r := newHostReg(t)
	h, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.foo.net"})
	require.NoError(t, err)

	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com", RemAddrs: []HostAddrInput{v4("192.0.2.1")}})
	assert.Equal(t, KindAssociation, storeErr(t, err).Kind)
	same, err := r.InfoHost("ns1.example.com")
	require.NoError(t, err)
	assert.Equal(t, h, same)

	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.foo.net", AddAddrs: []HostAddrInput{v4("192.0.2.7")}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)

	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com"})
	assert.Equal(t, KindMissing, storeErr(t, err).Kind)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com", RemAddrs: []HostAddrInput{v4("192.0.2.99")}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com", AddAddrs: []HostAddrInput{v4("192.0.2.1")}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)

	r.clock.Advance(time.Hour)
	up, err := r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com", AddAddrs: []HostAddrInput{v4("192.0.2.2")}, RemAddrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)
	assert.Equal(t, []string{"192.0.2.2"}, addrStrings(up))
	assert.Equal(t, "reg-a", up.UpID)
	assert.False(t, up.UpDate.IsZero())

	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns2.example.com", Addrs: []HostAddrInput{v4("192.0.2.3")}})
	require.NoError(t, err)
	_, err = r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com", NewName: sp("ns2.example.com")})
	assert.Equal(t, KindExists, storeErr(t, err).Kind)

	ren, err := r.UpdateHost("reg-a", HostUpdate{Name: "ns1.example.com", NewName: sp("NS9.example.com")})
	require.NoError(t, err)
	_, err = r.InfoHost("ns1.example.com")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	n, err := r.InfoHost("ns9.example.com")
	require.NoError(t, err)
	assert.Equal(t, h.ROID, n.ROID)
	assert.Equal(t, ren.Name, n.Name)
}

func TestHostSponsorshipAndDelete(t *testing.T) {
	r := newHostReg(t)
	_, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)
	_, err = r.UpdateHost("reg-b", HostUpdate{Name: "ns1.example.com", AddStatus: []string{"clientUpdateProhibited"}})
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	assert.Equal(t, KindNotSponsor, storeErr(t, r.DeleteHost("reg-b", "ns1.example.com")).Kind)
	require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
	assert.Equal(t, KindNotFound, storeErr(t, r.DeleteHost("reg-a", "ns1.example.com")).Kind)
}

func TestCheckHosts(t *testing.T) {
	r := newHostReg(t)
	_, err := r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)
	res := r.CheckHosts([]string{"NS1.example.com", "", "NS1.example.com", "ns2.example.com", "bad..name"})
	require.Len(t, res, 3)
	assert.False(t, res[0].Avail)
	assert.Equal(t, "In use", res[0].Reason)
	assert.True(t, res[1].Avail)
	assert.Equal(t, "invalid name", res[2].Reason)
}

func TestHostDeterminism(t *testing.T) {
	run := func() []string {
		r := newHostReg(t)
		var out []string
		_, err := r.CreateHost("reg-a", HostCreate{Name: "ns9.example.com"})
		require.Error(t, err) // must not consume an H number
		for _, n := range []string{"ns1", "ns2"} {
			h, err := r.CreateHost("reg-a", HostCreate{Name: n + ".example.com", Addrs: []HostAddrInput{v6("2001:db8::1"), v4("192.0.2.1")}})
			require.NoError(t, err)
			out = append(out, h.ROID)
			out = append(out, addrStrings(h)...)
		}
		return out
	}
	a, b := run(), run()
	assert.Equal(t, a, b)
	assert.Equal(t, "H1-MOCK", a[0])
}
