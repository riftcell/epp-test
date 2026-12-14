//go:build unit

package store

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sp(s string) *string { return &s }

func goodPostal() PostalInfoInput {
	return PostalInfoInput{Type: "int", Name: sp("A"), Org: sp("O"), Addr: &AddrInput{Street: []string{"S 1"}, City: sp("X"), CC: sp("DE")}}
}

func goodContact(id string) ContactCreate {
	return ContactCreate{ID: id, Postal: []PostalInfoInput{goodPostal()}, Email: sp("a@b.example"), AuthInfo: sp("pw")}
}

func storeErr(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	require.ErrorAs(t, err, &e)
	return e
}

func TestContactCreateValidation(t *testing.T) {
	mut := func(f func(*ContactCreate)) ContactCreate {
		c := goodContact("abc")
		f(&c)
		return c
	}
	addr := func(f func(*AddrInput)) ContactCreate {
		return mut(func(c *ContactCreate) {
			a := *c.Postal[0].Addr
			f(&a)
			c.Postal[0].Addr = &a
		})
	}
	rows := []struct {
		name  string
		in    ContactCreate
		kind  Kind
		value string
	}{
		{"id missing", mut(func(c *ContactCreate) { c.ID = "" }), KindMissing, "contact:id"},
		{"id short", mut(func(c *ContactCreate) { c.ID = "ab" }), KindSyntax, "ab"},
		{"id long", mut(func(c *ContactCreate) { c.ID = "12345678901234567" }), KindSyntax, "12345678901234567"},
		{"no postal", mut(func(c *ContactCreate) { c.Postal = nil }), KindMissing, "contact:postalInfo"},
		{"bad type", mut(func(c *ContactCreate) { c.Postal[0].Type = "xx" }), KindCommandSyntax, "contact:postalInfo"},
		{"no name", mut(func(c *ContactCreate) { c.Postal[0].Name = nil }), KindMissing, "contact:name"},
		{"no addr", mut(func(c *ContactCreate) { c.Postal[0].Addr = nil }), KindMissing, "contact:addr"},
		{"no city", addr(func(a *AddrInput) { a.City = nil }), KindMissing, "contact:city"},
		{"no cc", addr(func(a *AddrInput) { a.CC = nil }), KindMissing, "contact:cc"},
		{"bad cc", addr(func(a *AddrInput) { a.CC = sp("D1") }), KindSyntax, "D1"},
		{"same type twice", mut(func(c *ContactCreate) { c.Postal = append(c.Postal, goodPostal()) }), KindPolicy, "contact:postalInfo"},
		{"bad voice", mut(func(c *ContactCreate) { c.Voice = &Phone{Number: "123"} }), KindSyntax, "123"},
		{"bad fax", mut(func(c *ContactCreate) { c.Fax = &Phone{Number: "+49.x"} }), KindSyntax, "+49.x"},
		{"no email", mut(func(c *ContactCreate) { c.Email = nil }), KindMissing, "contact:email"},
		{"bad email", mut(func(c *ContactCreate) { c.Email = sp("nope") }), KindSyntax, "nope"},
		{"no auth", mut(func(c *ContactCreate) { c.AuthInfo = nil }), KindMissing, "contact:authInfo"},
		{"bad flag", mut(func(c *ContactCreate) { c.Disclose = &DiscloseInput{Flag: "2"} }), KindSyntax, "2"},
		{"bad disclose elem", mut(func(c *ContactCreate) {
			c.Disclose = &DiscloseInput{Flag: "1", Elements: []DiscloseElement{{Local: "zip"}}}
		}), KindSyntax, "zip"},
		{"bad disclose type", mut(func(c *ContactCreate) {
			c.Disclose = &DiscloseInput{Flag: "1", Elements: []DiscloseElement{{Local: "voice", Type: "int"}}}
		}), KindSyntax, "int"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			r := newReg(t, Options{})
			_, err := r.CreateContact("reg-a", row.in)
			e := storeErr(t, err)
			assert.Equal(t, row.kind, e.Kind)
			assert.Equal(t, row.value, e.Value)
		})
	}
}

func TestContactCreateExistsCaseAndROID(t *testing.T) {
	r := newReg(t, Options{})
	c1, err := r.CreateContact("reg-a", goodContact("ABC123"))
	require.NoError(t, err)
	assert.Equal(t, "C1-MOCK", c1.ROID)
	assert.Equal(t, r.clock.Now(), c1.CrDate)
	_, err = r.CreateContact("reg-a", goodContact("ABC123"))
	assert.Equal(t, KindExists, storeErr(t, err).Kind)
	bad := goodContact("zzz")
	bad.Email = nil
	_, err = r.CreateContact("reg-a", bad)
	require.Error(t, err)
	c2, err := r.CreateContact("reg-a", goodContact("abc123"))
	require.NoError(t, err)
	assert.Equal(t, "C2-MOCK", c2.ROID)
	res := r.CheckContacts([]string{"ABC123", "", "ABC123", "nu1", "ab"})
	assert.Equal(t, []CheckResult{
		{Name: "ABC123", Reason: "In use"}, {Name: "nu1", Avail: true}, {Name: "ab", Reason: "invalid id"},
	}, res)
}

func TestContactUpdateMergeAndClock(t *testing.T) {
	r := newReg(t, Options{})
	in := goodContact("c-1")
	in.Voice = &Phone{Number: "+49.123", Ext: "7"}
	created, err := r.CreateContact("reg-a", in)
	require.NoError(t, err)
	start, _ := time.Parse(time.RFC3339, "2026-01-15T10:00:00Z")
	assert.Equal(t, start, created.CrDate)

	r.clock.Advance(24 * time.Hour)
	c, err := r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", Chg: &ContactChange{Postal: []PostalInfoChange{{Type: "int", Name: sp("B")}}}})
	require.NoError(t, err)
	assert.Equal(t, start.Add(24*time.Hour), c.UpDate)
	assert.Equal(t, "reg-a", c.UpID)
	require.Len(t, c.Postal, 1)
	assert.Equal(t, "B", c.Postal[0].Name)
	assert.Equal(t, "O", c.Postal[0].Org)
	assert.Equal(t, "X", c.Postal[0].Addr.City)

	loc := PostalInfoChange{Type: "loc", Name: sp("L"), Addr: &AddrInput{City: sp("Y"), CC: sp("DE")}}
	c, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", Chg: &ContactChange{Postal: []PostalInfoChange{loc}}})
	require.NoError(t, err)
	require.Len(t, c.Postal, 2)
	assert.Equal(t, "int", c.Postal[0].Type)
	assert.Equal(t, "loc", c.Postal[1].Type)

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", Chg: &ContactChange{Voice: &PhoneChange{Clear: true}}})
	require.NoError(t, err)
	got, _, _ := r.InfoContact("reg-a", "c-1", nil)
	assert.Nil(t, got.Voice)
}

func TestContactUpdateFailureMutatesNothing(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("c-1"))
	require.NoError(t, err)
	before, _, _ := r.InfoContact("reg-a", "c-1", nil)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", Chg: &ContactChange{
		Email:  sp("new@x.example"),
		Postal: []PostalInfoChange{{Type: "loc", Name: sp("L")}},
	}})
	e := storeErr(t, err)
	assert.Equal(t, KindMissing, e.Kind)
	assert.Equal(t, "contact:addr", e.Value)
	after, _, _ := r.InfoContact("reg-a", "c-1", nil)
	assert.Equal(t, before, after)

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1"})
	assert.Equal(t, KindMissing, storeErr(t, err).Kind)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "nope1"})
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
}

func TestContactSponsorship(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.CreateContact("reg-a", goodContact("c-1"))
	require.NoError(t, err)
	_, err = r.UpdateContact("reg-b", ContactUpdate{ID: "c-1", AddStatus: []string{"clientUpdateProhibited"}})
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	assert.Equal(t, KindNotSponsor, storeErr(t, r.DeleteContact("reg-b", "c-1")).Kind)

	c, with, err := r.InfoContact("reg-b", "c-1", nil)
	require.NoError(t, err)
	assert.False(t, with)
	assert.Empty(t, c.AuthInfo)
	c, with, err = r.InfoContact("reg-b", "c-1", sp("pw"))
	require.NoError(t, err)
	assert.True(t, with)
	assert.Equal(t, "pw", c.AuthInfo)
	_, _, err = r.InfoContact("reg-b", "c-1", sp("wrong"))
	assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind)
	_, _, err = r.InfoContact("reg-b", "zzz", nil)
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", AddStatus: []string{"serverHold"}})
	assert.Equal(t, KindPolicy, storeErr(t, err).Kind) // server statuses are not client-settable

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", AddStatus: []string{"clientUpdateProhibited"}})
	require.NoError(t, err)
	c, _, _ = r.InfoContact("reg-a", "c-1", nil)
	assert.Equal(t, []string{"clientUpdateProhibited"}, c.Statuses)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "c-1", AddStatus: []string{"serverHold"}})
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind) // prohibition gate precedes status validation

	require.NoError(t, r.DeleteContact("reg-a", "c-1")) // clientUpdateProhibited does not block delete
	assert.Equal(t, KindNotFound, storeErr(t, r.DeleteContact("reg-a", "c-1")).Kind)
}

func TestContactLimit(t *testing.T) {
	r := newReg(t, Options{MaxObjects: 1})
	_, err := r.CreateContact("reg-a", goodContact("c-1"))
	require.NoError(t, err)
	_, err = r.CreateContact("reg-a", goodContact("c-2"))
	assert.Equal(t, KindLimit, storeErr(t, err).Kind)
}

func TestContactConcurrentCreate(t *testing.T) {
	r := newReg(t, Options{})
	var wg sync.WaitGroup
	roids := make(chan string, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.CreateContact("reg-a", goodContact(fmt.Sprintf("c-%02d", i)))
			if assert.NoError(t, err) {
				roids <- c.ROID
			}
		}()
	}
	wg.Wait()
	close(roids)
	seen := map[string]bool{}
	for id := range roids {
		seen[id] = true
	}
	assert.Len(t, seen, 50)
	for i := 1; i <= 50; i++ {
		assert.True(t, seen[fmt.Sprintf("C%d-MOCK", i)])
	}
}
