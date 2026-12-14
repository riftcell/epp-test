//go:build unit

package store

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustRegistrant(t *testing.T, r *Registry, id string) {
	t.Helper()
	_, err := r.CreateContact("reg-a", ContactCreate{
		ID:       id,
		Postal:   []PostalInfoInput{{Type: "int", Name: sp("Reg Holder"), Addr: &AddrInput{City: sp("Berlin"), CC: sp("DE")}}},
		Email:    sp("holder@example.com"),
		AuthInfo: sp("pw-" + id),
	})
	if err != nil {
		require.Equal(t, KindExists, storeErr(t, err).Kind)
	}
}

func mustDomain(t *testing.T, r *Registry, clID, name string) DomainView {
	t.Helper()
	mustRegistrant(t, r, "regc1")
	v, err := r.CreateDomain(clID, DomainCreate{Name: name, Registrant: "regc1"})
	require.NoError(t, err)
	return v
}

func ts(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	require.NoError(t, err)
	return v
}

func TestCreateDomain(t *testing.T) {
	r := newReg(t, Options{})
	mustRegistrant(t, r, "regc1")
	d, err := r.CreateDomain("reg-a", DomainCreate{Name: "Example.COM", Registrant: "regc1"})
	require.NoError(t, err)
	assert.Equal(t, "example.com", d.Name)
	assert.Equal(t, "1-MOCK", d.ROID)
	assert.Equal(t, "reg-a", d.ClID)
	assert.Equal(t, "reg-a", d.CrID)
	assert.Equal(t, ts(t, "2026-01-15T10:00:00Z"), d.CrDate)
	assert.Equal(t, ts(t, "2027-01-15T10:00:00Z"), d.ExDate)
	assert.Len(t, d.AuthInfo, 16)
	assert.Equal(t, []string{"inactive"}, d.Statuses)
	assert.Empty(t, d.NS)

	kind := func(in DomainCreate) Kind {
		_, err := r.CreateDomain("reg-a", in)
		return storeErr(t, err).Kind
	}
	assert.Equal(t, KindExists, kind(DomainCreate{Name: "example.com", Registrant: "regc1"}))
	assert.Equal(t, KindPolicy, kind(DomainCreate{Name: "r0.com", Period: "0", Registrant: "regc1"}))
	assert.Equal(t, KindPolicy, kind(DomainCreate{Name: "r1.com", Period: "100", Registrant: "regc1"}))
	assert.Equal(t, KindPolicy, kind(DomainCreate{Name: "r1m.com", Period: "11", PeriodUnit: "m", Registrant: "regc1"}))
	assert.Equal(t, KindSyntax, kind(DomainCreate{Name: "r2.com", Period: "x", Registrant: "regc1"}))
	assert.Equal(t, KindSyntax, kind(DomainCreate{Name: "r3.com", Period: "1", PeriodUnit: "d", Registrant: "regc1"}))
	assert.Equal(t, KindMissing, kind(DomainCreate{}))

	d2, err := r.CreateDomain("reg-a", DomainCreate{Name: "two.com", Period: "2", PeriodUnit: "y", Registrant: "regc1"})
	require.NoError(t, err)
	assert.Equal(t, "2-MOCK", d2.ROID)
	assert.Equal(t, ts(t, "2028-01-15T10:00:00Z"), d2.ExDate)
	d3, err := r.CreateDomain("reg-a", DomainCreate{Name: "six.com", Period: "12", PeriodUnit: "m", Registrant: "regc1"})
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2027-01-15T10:00:00Z"), d3.ExDate)
}

func TestCreateDomainLimit(t *testing.T) {
	r := newReg(t, Options{MaxObjects: 2})
	mustRegistrant(t, r, "regc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "a.com", Registrant: "regc1"})
	require.NoError(t, err)
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "b.com", Registrant: "regc1"})
	assert.Equal(t, KindLimit, storeErr(t, err).Kind)
}

func addHosts(t *testing.T, r *Registry, names ...string) {
	t.Helper()
	for _, n := range names {
		_, err := r.CreateHost("reg-a", HostCreate{Name: n})
		require.NoError(t, err)
	}
}

func TestCreateDomainReferences(t *testing.T) {
	r := newReg(t, Options{})
	mustRegistrant(t, r, "regc1")
	mustRegistrant(t, r, "adm1")
	addHosts(t, r, "ns1.ext.net", "ns2.ext.net")
	create := func(in DomainCreate) (DomainView, *Error) {
		v, err := r.CreateDomain("reg-a", in)
		if err == nil {
			return v, nil
		}
		return v, storeErr(t, err)
	}
	base := func() DomainCreate { return DomainCreate{Name: "x.com", Registrant: "regc1"} }

	_, e := create(DomainCreate{Name: "x.com"})
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "domain:registrant", e.Value)

	in := base()
	in.Registrant = "nobody"
	_, e = create(in)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "nobody", e.Value)

	in = base()
	in.Contacts = []DomainContact{{"admin", "ghost"}}
	_, e = create(in)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "ghost", e.Value)

	in = base()
	in.Contacts = []DomainContact{{"owner", "adm1"}}
	_, e = create(in)
	assert.Equal(t, KindSyntax, e.Kind)
	assert.Equal(t, "owner", e.Value)

	in = base()
	in.Contacts = []DomainContact{{"admin", "adm1"}, {"admin", "adm1"}}
	_, e = create(in)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "adm1", e.Value)

	in = base()
	in.NS = []string{"ns1.ext.net"}
	_, e = create(in)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "domain:ns", e.Value)

	in.NS = []string{"ns1.ext.net", "NS1.EXT.NET"}
	_, e = create(in)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "ns1.ext.net", e.Value)

	in.NS = []string{"ns1.ext.net", "nsX.ext.net"}
	_, e = create(in)
	assert.Equal(t, KindNotFound, e.Kind)
	assert.Equal(t, "nsx.ext.net", e.Value)

	in = base()
	in.HostAttr = true
	_, e = create(in)
	assert.Equal(t, KindUnimplemented, e.Kind)
	assert.Equal(t, "domain:hostAttr", e.Value)

	var many []string
	for i := range 14 {
		n := "h" + strconv.Itoa(i) + ".ext.net"
		addHosts(t, r, n)
		many = append(many, n)
	}
	in = base()
	in.NS = many
	_, e = create(in)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "domain:ns", e.Value)

	in = base()
	in.NS = []string{"ns2.ext.net", "ns1.ext.net"}
	in.Contacts = []DomainContact{{"tech", "adm1"}, {"admin", "adm1"}}
	v, e := create(in)
	require.Nil(t, e)
	assert.Equal(t, []string{"ns1.ext.net", "ns2.ext.net"}, v.NS)
	assert.Equal(t, []string{"ok"}, v.Statuses)
	assert.Equal(t, []DomainContact{{"admin", "adm1"}, {"tech", "adm1"}}, v.Contacts)
	assert.Contains(t, r.contactRefs["regc1"], "x.com")
	assert.Contains(t, r.contactRefs["adm1"], "x.com")
	assert.Contains(t, r.hostRefs[r.hosts["ns1.ext.net"]], "x.com")
	assert.True(t, r.contactLinked("adm1"))
	assert.True(t, r.hostLinked(r.hosts["ns2.ext.net"]))
	assert.Equal(t, "x.com", firstRef(r.contactRefs["adm1"]))
	r.unlinkDomain(r.domains["x.com"])
	assert.False(t, r.contactLinked("adm1"))
	assert.Empty(t, r.hostRefs)
}

func TestCreateDomainAtomicOnError(t *testing.T) {
	r := newReg(t, Options{})
	mustRegistrant(t, r, "regc1")
	addHosts(t, r, "ns1.ext.net")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "a.com", Registrant: "regc1", NS: []string{"ns1.ext.net", "nsx.ext.net"}})
	require.Error(t, err)
	assert.Empty(t, r.domains)
	assert.Empty(t, r.contactRefs)
	assert.Empty(t, r.hostRefs)
	assert.Zero(t, r.nextDomain)
	d := mustDomain(t, r, "reg-a", "a.com")
	assert.Equal(t, "1-MOCK", d.ROID)
}

func TestCreateDomainMonthEnd(t *testing.T) {
	r := newReg(t, Options{})
	r.clock.Set(ts(t, "2026-01-31T10:00:00Z"))
	mustRegistrant(t, r, "regc1")
	v, err := r.CreateDomain("reg-a", DomainCreate{Name: "a.com", Registrant: "regc1", Period: "12", PeriodUnit: "m"})
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2027-01-31T10:00:00Z"), v.ExDate)
	assert.Equal(t, ts(t, "2026-02-28T10:00:00Z"), AddMonths(v.CrDate, 1))
}

func TestInfoDomain(t *testing.T) {
	r := newReg(t, Options{})
	mustRegistrant(t, r, "regc1")
	addHosts(t, r, "ns1.ext.net", "ns2.ext.net")
	d, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", NS: []string{"ns1.ext.net", "ns2.ext.net"}, AuthInfo: "pw1"})
	require.NoError(t, err)
	assert.Equal(t, "pw1", d.AuthInfo)
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns1.example.com", Addrs: []HostAddrInput{v4("192.0.2.1")}})
	require.NoError(t, err)

	v, with, err := r.InfoDomain("reg-a", "EXAMPLE.com", nil, "")
	require.NoError(t, err)
	assert.True(t, with)
	assert.Equal(t, "pw1", v.AuthInfo)
	assert.Equal(t, []string{"ns1.ext.net", "ns2.ext.net"}, v.NS)
	assert.Equal(t, []string{"ns1.example.com"}, v.Hosts)

	v, with, err = r.InfoDomain("reg-b", "example.com", nil, "all")
	require.NoError(t, err)
	assert.False(t, with)
	assert.Empty(t, v.AuthInfo)

	_, _, err = r.InfoDomain("reg-b", "example.com", sp("bad"), "")
	assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind)
	v, with, err = r.InfoDomain("reg-b", "example.com", sp("pw1"), "")
	require.NoError(t, err)
	assert.True(t, with)
	assert.Equal(t, "pw1", v.AuthInfo)

	v, _, _ = r.InfoDomain("reg-a", "example.com", nil, "del")
	assert.Len(t, v.NS, 2)
	assert.Empty(t, v.Hosts)
	v, _, _ = r.InfoDomain("reg-a", "example.com", nil, "sub")
	assert.Empty(t, v.NS)
	assert.Equal(t, []string{"ns1.example.com"}, v.Hosts)
	v, _, _ = r.InfoDomain("reg-a", "example.com", nil, "none")
	assert.Empty(t, v.NS)
	assert.Empty(t, v.Hosts)

	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "bogus")
	assert.Equal(t, KindSyntax, storeErr(t, err).Kind)
	_, _, err = r.InfoDomain("reg-a", "none.com", nil, "")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
}

func TestCheckDomains(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	got := r.CheckDomains([]string{"example.com", "EXAMPLE.com", "new.example", "a_b.example", "", "new.example"})
	assert.Equal(t, []CheckResult{
		{"example.com", false, "In use"},
		{"EXAMPLE.com", false, "In use"},
		{"new.example", true, ""},
		{"a_b.example", false, "invalid name"},
	}, got)
}

func TestCheckDomainsPendingDelete(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	r.domains["example.com"].Statuses = []string{"pendingDelete"}
	got := r.CheckDomains([]string{"example.com"})
	assert.Equal(t, "Pending delete", got[0].Reason)
}
