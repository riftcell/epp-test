//go:build unit

package seed

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

const extSeed = `
messages:
  - clID: reg-a
    msg: with ext
    ext: '<e:x xmlns:e="urn:e"/>'
    panData:
      name: a.com
      result: true
      clTRID: cl-1
      svTRID: sv-1
  - clID: reg-a
    msg: plain
`

func TestSeedExtAndPanTRIDsRoundTrip(t *testing.T) {
	sd, err := Parse("ext.yaml", []byte(extSeed))
	require.NoError(t, err)
	snap, err := sd.Build(start)
	require.NoError(t, err)
	require.Len(t, snap.Messages, 2)
	assert.Equal(t, `<e:x xmlns:e="urn:e"/>`, snap.Messages[0].Ext)
	assert.Equal(t, "cl-1", snap.Messages[0].Pan.ClTRID)
	assert.Equal(t, "sv-1", snap.Messages[0].Pan.SvTRID)

	out, err := yaml.Marshal(FromSnapshot(snap, true))
	require.NoError(t, err)
	sd2, err := Parse("out.yaml", out)
	require.NoError(t, err)
	snap2, err := sd2.Build(start)
	require.NoError(t, err)
	assert.Equal(t, snap.Messages, snap2.Messages)

	plain, err := yaml.Marshal(FromSnapshot(store.Snapshot{Messages: []store.SnapMessage{snap.Messages[1]}}, true))
	require.NoError(t, err)
	assert.NotContains(t, string(plain), "ext:")
	assert.NotContains(t, string(plain), "clTRID")
	assert.NotContains(t, string(plain), "svTRID")
}
