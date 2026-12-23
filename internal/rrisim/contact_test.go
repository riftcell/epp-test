//go:build unit

package rrisim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const acc = "DENIC-1000042"

func person(h string, extra ...string) Request {
	kv := append([]string{"handle", h, "type", "PERSON", "name", "N", "address", "Street 1", "postalcode", "12345",
		"city", "Berlin", "countrycode", "DE", "email", "a@b.de"}, extra...)
	return mkReq(acc, kv...)
}

func TestContactCreate(t *testing.T) {
	r := newReg(t, Policy{})
	q := person(acc + "-P1")
	q.CTID = "c1"
	resp := r.ContactCreate(q)
	assert.Equal(t, "success", resp.Result)
	assert.Equal(t, "c1", resp.CTID)
	assert.Equal(t, CodeMockHandleExists.ID, firstCode(r.ContactCreate(person(acc+"-P1"))))
	assert.Equal(t, CodeMockHandlePrefix.ID, firstCode(r.ContactCreate(person("DENIC-1-P1"))))
	assert.Equal(t, CodeMockHandlePrefix.ID, firstCode(r.ContactCreate(person("junk"))))
	open := mkReq("alice", "handle", "x1", "type", "request")
	assert.Equal(t, "success", r.ContactCreate(open).Result)
}

func TestContactCreateValidation(t *testing.T) {
	r := newReg(t, Policy{})
	base := func(drop string, over ...string) Request {
		q := person(acc + "-V")
		if drop != "" {
			delete(q.Fields, drop)
		}
		for i := 0; i+1 < len(over); i += 2 {
			q.Fields[over[i]] = []string{over[i+1]}
		}
		return q
	}
	cases := []struct {
		name string
		q    Request
		want Code
	}{
		{"no handle", mkReq(acc, "type", "PERSON"), CodeBadKV},
		{"no type", base("type"), CodeContactTypeOnce},
		{"bad type", base("", "type", "X"), CodeContactTypeBad},
		{"no name", base("name"), CodeContactNameMissing},
		{"no postal", base("postalcode"), CodeContactPostalMissing},
		{"no city", base("city"), CodeContactCityMissing},
		{"no country", base("countrycode"), CodeContactCountryMissing},
		{"bad country", base("", "countrycode", "de"), CodeContactCountryBad},
		{"no email", base("email"), CodeContactEmailBad},
		{"bad email", base("", "email", "nope"), CodeContactEmailBad},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "no handle" {
				c.q.Fields["handle"] = nil
			}
			assert.Equal(t, c.want.ID, firstCode(r.ContactCreate(c.q)))
		})
	}
	assert.Equal(t, "success", r.ContactCreate(base("")).Result, "phone not required")
}

func TestContactCheckInfo(t *testing.T) {
	r := newReg(t, Policy{})
	require.Equal(t, "success", r.ContactCreate(person(acc+"-P1", "phone", "+49.1")).Result)
	st := func(h string) string {
		return r.ContactCheck(mkReq("DENIC-9", "handle", h)).Fields[1].Value
	}
	assert.Equal(t, "exists", st(acc+"-P1"))
	assert.Equal(t, "free", st(acc+"-P2"))
	assert.Equal(t, StatusInvalid, st("bogus"))

	own := r.ContactInfo(mkReq(acc, "handle", acc+"-P1"))
	keys := []string{}
	for _, f := range own.Fields {
		keys = append(keys, f.Key)
	}
	assert.Equal(t, []string{"Handle", "Type", "Name", "Address", "PostalCode", "City", "CountryCode", "Email", "Phone", "Changed"}, keys)
	foreign := r.ContactInfo(mkReq("DENIC-9", "handle", acc+"-P1"))
	assert.Equal(t, []KV{{"Handle", acc + "-P1"}, {"Type", "PERSON"}}, foreign.Fields)
	assert.Equal(t, CodeContactNotExist.ID, firstCode(r.ContactInfo(mkReq(acc, "handle", acc+"-ZZ"))))
}
