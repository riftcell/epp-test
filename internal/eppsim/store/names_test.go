//go:build unit

package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeName(t *testing.T) {
	for in, want := range map[string]string{
		"EXAMPLE.Com":       "example.com",
		"München.DE":        "xn--mnchen-3ya.de",
		"XN--MNCHEN-3YA.DE": "xn--mnchen-3ya.de",
	} {
		got, err := NormalizeName(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got)
	}
	long := strings.Repeat("a.", 127) + "a"
	for _, bad := range []string{"a_b.com", "-a.com", "a..com", "ns1.a.example.", "", long, strings.Repeat("a", 64) + ".com"} {
		_, err := NormalizeName(bad)
		var e *Error
		require.ErrorAs(t, err, &e, bad)
		assert.Equal(t, KindSyntax, e.Kind, bad)
	}
}

func TestParentAndZones(t *testing.T) {
	r := newReg(t, Options{ServedTLDs: []string{"NET"}})
	mustRegistrant(t, r, "regc1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1"})
	require.NoError(t, err)
	assert.Equal(t, "example.com", r.parentOf("ns1.example.com"))
	assert.Equal(t, "", r.parentOf("ns1.other.com"))
	assert.Equal(t, "com", r.servedZoneOf("ns1.other.com"))
	assert.Equal(t, "net", r.servedZoneOf("ns1.foo.net"))
	assert.Equal(t, "", r.servedZoneOf("ns1.foo.org"))
	assert.Equal(t, "foo.net", candidateParent("ns1.sub.foo.net", "net"))
}
