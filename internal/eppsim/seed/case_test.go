//go:build unit

package seed

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestSeedCaseRoundTrip(t *testing.T) {
	src := lockHead + `    statuses: [serverHold]
    case:
      opened: "2027-01-10T00:00:00Z"
      deactivation: "2027-01-12T00:00:00Z"
      deletion: "2027-02-01T00:00:00Z"
      held: true
      hold_added: true
`
	r, err := loadLock(t, strings.TrimPrefix(src, lockHead))
	require.NoError(t, err)
	snap := r.Snapshot()
	require.NotNil(t, snap.Domains[0].Case)
	assert.True(t, snap.Domains[0].Case.Held)
	data, _ := roundTrip(t, r)
	assert.Contains(t, data, "hold_added: true")

	// state -> seed -> state is byte-stable
	_, r2 := roundTrip(t, r)
	d2, err := yaml.Marshal(FromSnapshot(r2.Snapshot(), false))
	require.NoError(t, err)
	assert.Equal(t, data, string(d2))
}

func TestSeedNoCaseNoKey(t *testing.T) {
	r, err := loadLock(t, "")
	require.NoError(t, err)
	out, err := yaml.Marshal(FromSnapshot(r.Snapshot(), false))
	require.NoError(t, err)
	assert.NotContains(t, string(out), "case")
	_ = store.Snapshot{}
}
