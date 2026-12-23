//go:build unit

package admin_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// lookupSample is the snippet shown in the docs.
const lookupSample = `st, _ := sim.State("")
d, ok := st.Domain("EXAMPLE.test.") // case-insensitive, trailing dot ignored
c, ok := st.Contact("CON1")           // contact ids are exact
h, ok := st.Host("NS1.example.test")`

const lookupSeed = `
contacts:
  - id: CON1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
hosts:
  - name: ns1.example.test
    clID: reg-a
domains:
  - name: Example.Test
    clID: reg-a
    registrant: CON1
    authInfo: s3cretAuth
`

// TestStateLookup shows the typed lookups on the exported State (MOCK-12).
func TestStateLookup(t *testing.T) {
	sim := startSim(t, eppmock.WithSeedYAML([]byte(lookupSeed)))
	st, err := sim.State("")
	require.NoError(t, err)

	d, ok := st.Domain("EXAMPLE.test.")
	assert.True(t, ok)
	assert.Equal(t, "reg-a", d.ClID)
	_, ok = st.Contact("CON1")
	assert.True(t, ok)
	_, ok = st.Contact("con1")
	assert.False(t, ok)
	_, ok = st.Host("NS1.example.test")
	assert.True(t, ok)
	_, ok = st.Domain("nope.test")
	assert.False(t, ok)
}
