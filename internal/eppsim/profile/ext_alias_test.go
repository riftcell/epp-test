//go:build unit

package profile

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEuridExtAliases(t *testing.T) {
	p, err := Get("eurid")
	require.NoError(t, err)
	const canon = "urn:ietf:params:xml:ns:contact-ext-1.3"
	const alias = "http://www.eurid.eu/xml/epp/contact-ext-1.4"
	assert.Equal(t, canon, p.ExtAliases()[alias])
	assert.Equal(t, canon, p.CanonicalExt(alias))
	assert.Equal(t, canon, p.CanonicalExt(canon))
	assert.Equal(t, "urn:x:other", p.CanonicalExt("urn:x:other"))
	assert.Equal(t, "urn:ietf:params:xml:ns:authInfo-1.1", p.CanonicalExt("http://www.eurid.eu/xml/epp/authInfo-1.1"))
	nss := p.ExtNamespaces(canon)
	assert.Equal(t, canon, nss[0])
	assert.Contains(t, nss, alias)
	assert.NotContains(t, p.ExtURIs(), alias)
	assert.NotContains(t, p.ExtURIs(), "urn:ietf:params:xml:ns:authInfo-1.1")
}

func TestOtherProfilesHaveNoAliases(t *testing.T) {
	for _, n := range []string{"generic", "internetx"} {
		p, err := Get(n)
		require.NoError(t, err)
		assert.Empty(t, p.ExtAliases(), n)
		assert.Equal(t, "x", p.CanonicalExt("x"))
	}
}

// nicat declares identity aliases only: they let the unadvertised delete and withdraw namespaces be declared
// at login without changing the greeting.
func TestNicatAliasesAreIdentity(t *testing.T) {
	p, err := Get("nicat")
	require.NoError(t, err)
	require.Len(t, p.ExtAliases(), 2)
	for a, c := range p.ExtAliases() {
		assert.Equal(t, a, c)
		assert.NotContains(t, p.ExtURIs(), a)
	}
}
