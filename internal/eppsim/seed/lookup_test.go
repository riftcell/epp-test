//go:build unit

package seed

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func lookupSeed() *Seed {
	return &Seed{
		Contacts: []Contact{{ID: "C1"}},
		Hosts:    []Host{{Name: "ns1.example.test"}},
		Domains:  []Domain{{Name: "example.test", ClID: "reg"}},
	}
}

func TestLookupDomain(t *testing.T) {
	s := lookupSeed()
	for _, q := range []string{"example.test", "EXAMPLE.test", "example.test."} {
		d, ok := s.Domain(q)
		assert.True(t, ok, q)
		assert.Equal(t, "reg", d.ClID)
	}
	d, ok := s.Domain("missing.test")
	assert.False(t, ok)
	assert.Equal(t, Domain{}, d)
}

func TestLookupContact(t *testing.T) {
	s := lookupSeed()
	c, ok := s.Contact("C1")
	assert.True(t, ok)
	assert.Equal(t, "C1", c.ID)
	_, ok = s.Contact("c1")
	assert.False(t, ok)
}

func TestLookupHost(t *testing.T) {
	s := lookupSeed()
	for _, q := range []string{"NS1.Example.Test", "ns1.example.test."} {
		_, ok := s.Host(q)
		assert.True(t, ok, q)
	}
	_, ok := s.Host("ns2.example.test")
	assert.False(t, ok)
}

func TestLookupHandBuiltUnnormalised(t *testing.T) {
	s := &Seed{Domains: []Domain{{Name: "Example.TEST."}}}
	_, ok := s.Domain("example.test")
	assert.True(t, ok)
}

func TestLookupNilSeed(t *testing.T) {
	var s *Seed
	_, ok := s.Domain("a.test")
	assert.False(t, ok)
	_, ok = s.Contact("C1")
	assert.False(t, ok)
	_, ok = s.Host("a.test")
	assert.False(t, ok)
}
