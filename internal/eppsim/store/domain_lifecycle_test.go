//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renew(r *Registry, cur, period, unit string) (DomainView, error) {
	return r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: cur, Period: period, PeriodUnit: unit})
}

func TestRenewDomain(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	r.clock.Advance(time.Hour)
	v, err := renew(r, "2027-01-15", "1", "y")
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2028-01-15T10:00:00Z"), v.ExDate)
	assert.Equal(t, "reg-a", v.UpID)
	assert.Equal(t, r.clock.Now(), v.UpDate)
	_, err = renew(r, "2027-01-15", "1", "y")
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)

	_, err = renew(r, "", "1", "y")
	e := storeErr(t, err)
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "domain:curExpDate", e.Value)
	_, err = r.RenewDomain("reg-b", DomainRenew{Name: "example.com", CurExpDate: "2028-01-15"})
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "no.com", CurExpDate: "2028-01-15"})
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	_, err = renew(r, "2028-01-15", "0", "y")
	e = storeErr(t, err)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "domain:period", e.Value)
	v, err = renew(r, "2028-01-15", "", "")
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2029-01-15T10:00:00Z"), v.ExDate)

	_, err = upd(r, DomainUpdate{AddStatus: []string{"clientRenewProhibited"}})
	require.NoError(t, err)
	_, err = renew(r, "2029-01-15", "1", "y")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = upd(r, DomainUpdate{RemStatus: []string{"clientRenewProhibited"}})
	require.NoError(t, err)
	require.NoError(t, r.SetServerStatus("example.com", "serverRenewProhibited"))
	_, err = renew(r, "2029-01-15", "1", "y")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
}

func TestRenewCap(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	v, err := renew(r, "2027-01-15", "9", "y")
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2036-01-15T10:00:00Z"), v.ExDate)

	r = newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	_, err = renew(r, "2027-01-15", "10", "y")
	e := storeErr(t, err)
	assert.Equal(t, KindPolicy, e.Kind)
	assert.Equal(t, "domain:period", e.Value)

	r = newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	v, err = renew(r, "2027-01-15", "108", "m")
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2036-01-15T10:00:00Z"), v.ExDate)
	r = newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	_, err = renew(r, "2027-01-15", "109", "m")
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind)
}

func TestRenewMonthEndLeap(t *testing.T) {
	r := newReg(t, Options{})
	r.clock.Set(ts(t, "2024-02-29T10:00:00Z"))
	v := mustDomain(t, r, "reg-a", "example.com")
	assert.Equal(t, ts(t, "2025-02-28T10:00:00Z"), v.ExDate)
	v, err := renew(r, "2025-02-28", "12", "m")
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2026-02-28T10:00:00Z"), v.ExDate)

	r = newReg(t, Options{})
	r.clock.Set(ts(t, "2026-01-31T10:00:00Z"))
	v = mustDomain(t, r, "reg-a", "example.com")
	assert.Equal(t, ts(t, "2027-01-31T10:00:00Z"), v.ExDate)
	v, err = renew(r, "2027-01-31", "13", "m")
	require.NoError(t, err)
	assert.Equal(t, ts(t, "2028-02-29T10:00:00Z"), v.ExDate)
}

func TestDeleteDomainImmediate(t *testing.T) {
	r := updFixture(t, Options{})
	_, err := r.DeleteDomain("reg-b", "example.com")
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	_, err = r.DeleteDomain("reg-a", "none.com")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.False(t, pending)
	assert.True(t, r.CheckDomains([]string{"example.com"})[0].Avail)
	assert.Empty(t, r.contactRefs["regc1"])
	assert.Empty(t, r.hostRefs[r.hosts["ns1.ext.net"]])
	c, _, _ := r.InfoContact("reg-a", "regc1", nil)
	assert.False(t, c.Linked)
}

func TestDeleteDomainSubordinateHost(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	for _, h := range []string{"ns2.example.com", "ns1.example.com"} {
		_, err := r.CreateHost("reg-a", HostCreate{Name: h, Addrs: []HostAddrInput{{Value: "192.0.2.1"}}})
		require.NoError(t, err)
	}
	_, err := r.DeleteDomain("reg-a", "example.com")
	e := storeErr(t, err)
	assert.Equal(t, KindAssociation, e.Kind)
	assert.Equal(t, "ns1.example.com", e.Value)
	require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
	require.NoError(t, r.DeleteHost("reg-a", "ns2.example.com"))
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
}

func TestDeleteDomainProhibited(t *testing.T) {
	r := updFixture(t, Options{})
	_, err := upd(r, DomainUpdate{AddStatus: []string{"clientDeleteProhibited"}})
	require.NoError(t, err)
	_, err = r.DeleteDomain("reg-a", "example.com")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = upd(r, DomainUpdate{RemStatus: []string{"clientDeleteProhibited"}})
	require.NoError(t, err)
	require.NoError(t, r.SetServerStatus("example.com", "serverDeleteProhibited"))
	_, err = r.DeleteDomain("reg-a", "example.com")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
}

func TestDeleteGracePurge(t *testing.T) {
	r := updFixture(t, Options{DeleteGrace: 24 * time.Hour})
	_, err := upd(r, DomainUpdate{AddStatus: []string{"clientHold"}})
	require.NoError(t, err)
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.True(t, pending)
	v, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"clientHold", "pendingDelete"}, v.Statuses)
	assert.Equal(t, "Pending delete", r.CheckDomains([]string{"example.com"})[0].Reason)

	_, err = upd(r, DomainUpdate{AddStatus: []string{"clientRenewProhibited"}})
	assert.Equal(t, "pendingDelete", storeErr(t, err).Value)
	_, err = renew(r, "2027-01-15", "1", "y")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = r.DeleteDomain("reg-a", "example.com")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1"})
	assert.Equal(t, KindExists, storeErr(t, err).Kind)
	c, _, _ := r.InfoContact("reg-a", "regc1", nil)
	assert.True(t, c.Linked)
	_, err = r.CreateHost("reg-a", HostCreate{Name: "ns9.example.com", Addrs: []HostAddrInput{{Value: "192.0.2.9"}}})
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)

	r.clock.Advance(23*time.Hour + 59*time.Minute)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	r.clock.Advance(time.Minute)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	assert.True(t, r.CheckDomains([]string{"example.com"})[0].Avail)
	c, _, _ = r.InfoContact("reg-a", "regc1", nil)
	assert.False(t, c.Linked)
	assert.Empty(t, r.hostRefs)
	require.NoError(t, r.DeleteContact("reg-a", "regc1"))
}

func TestPurgeOrder(t *testing.T) {
	r := newReg(t, Options{DeleteGrace: 24 * time.Hour})
	mustDomain(t, r, "reg-a", "a.com")
	mustDomain(t, r, "reg-a", "b.com")
	_, err := r.DeleteDomain("reg-a", "b.com")
	require.NoError(t, err)
	r.clock.Advance(12 * time.Hour)
	_, err = r.DeleteDomain("reg-a", "a.com")
	require.NoError(t, err)
	r.clock.Advance(12 * time.Hour)
	assert.True(t, r.CheckDomains([]string{"b.com"})[0].Avail)
	assert.Equal(t, "Pending delete", r.CheckDomains([]string{"a.com"})[0].Reason)
	r.clock.Advance(12 * time.Hour)
	assert.True(t, r.CheckDomains([]string{"a.com"})[0].Avail)
	assert.True(t, r.nextPurge.IsZero())
}

func TestServerStatus(t *testing.T) {
	r := updFixture(t, Options{})
	require.NoError(t, r.SetServerStatus("EXAMPLE.COM", "serverUpdateProhibited"))
	v, _, _ := r.InfoDomain("reg-a", "example.com", nil, "")
	assert.Contains(t, v.Statuses, "serverUpdateProhibited")
	assert.NotContains(t, v.Statuses, "ok")
	assert.Equal(t, "reg-a", v.CrID)
	assert.True(t, v.UpDate.IsZero())
	_, err := upd(r, DomainUpdate{AddNS: []string{"ns3.ext.net"}})
	e := storeErr(t, err)
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "serverUpdateProhibited", e.Value)
	assert.Equal(t, KindPolicy, storeErr(t, r.SetServerStatus("example.com", "serverUpdateProhibited")).Kind)
	require.NoError(t, r.ClearServerStatus("example.com", "serverUpdateProhibited"))
	assert.Equal(t, KindPolicy, storeErr(t, r.ClearServerStatus("example.com", "serverUpdateProhibited")).Kind)
	_, err = upd(r, DomainUpdate{AddNS: []string{"ns3.ext.net"}})
	require.NoError(t, err)

	require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
	_, err = renew(r, "2027-01-15", "1", "y")
	require.NoError(t, err)
	for _, s := range []string{"clientHold", "ok", "inactive", "linked", "pendingDelete", "bogus"} {
		e := storeErr(t, r.SetServerStatus("example.com", s))
		assert.Equal(t, KindPolicy, e.Kind, s)
		assert.Equal(t, s, e.Value)
	}
	assert.Equal(t, KindNotFound, storeErr(t, r.SetServerStatus("none.com", "serverHold")).Kind)
}

func TestServerStatusPendingDelete(t *testing.T) {
	r := newReg(t, Options{DeleteGrace: time.Hour})
	mustDomain(t, r, "reg-a", "example.com")
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	e := storeErr(t, r.SetServerStatus("example.com", "serverDeleteProhibited"))
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "pendingDelete", e.Value)
	require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
}
