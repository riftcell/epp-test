//go:build unit

package seed

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const good = `
version: 1
contacts:
  - {handle: DENIC-1000006-1, regacc: "1000006", type: PERSON, name: A}
domains:
  - {name: example.de, regacc: "1000006", holders: [DENIC-1000006-1]}
`

func TestParseOK(t *testing.T) {
	s, err := Parse("t", []byte(good))
	require.NoError(t, err)
	assert.Len(t, s.Domains, 1)
}

func TestParseRejects(t *testing.T) {
	for name, in := range map[string]string{
		"v2":      "version: 2\n",
		"missing": "domains: []\n",
		"unknown": "version: 1\nbogus: 1\n",
		"empty":   "  \n",
	} {
		_, err := Parse("t", []byte(in))
		assert.Error(t, err, name)
	}
	_, err := Parse("t", []byte("version: 2\n"))
	assert.Contains(t, err.Error(), "version")
	_, err = Parse("t", []byte("version: 1\nbogus: 1\n"))
	assert.Contains(t, err.Error(), "bogus")
}

func TestParseJSON(t *testing.T) {
	s := &Seed{Version: 1, Now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		Domains: []Domain{{Name: "a.de", RegAcc: "1"}}}
	b, err := json.Marshal(s)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "created")
	got, err := Parse("j", b)
	require.NoError(t, err)
	assert.True(t, got.Now.Equal(s.Now))
}

func TestValidateAggregates(t *testing.T) {
	in := `version: 1
contacts:
  - {handle: "", regacc: "", type: X}
domains:
  - {name: a.de, regacc: "1", status: failed}
  - {name: b.de, regacc: "1", status: redemptionPeriod}
`
	_, err := Parse("t", []byte(in))
	require.Error(t, err)
	for _, w := range []string{"handle required", "type must be", "failed_deadline", "redemption_end", "deleted_by"} {
		assert.Contains(t, err.Error(), w)
	}
}

func TestMarshalRoundTripAndOmit(t *testing.T) {
	s, err := Parse("t", []byte(good))
	require.NoError(t, err)
	b, err := Marshal(s)
	require.NoError(t, err)
	assert.False(t, strings.Contains(string(b), "0001-01-01"), string(b))
	s2, err := Parse("t", b)
	require.NoError(t, err)
	assert.Equal(t, s, s2)
}

func TestQueueSeedValidation(t *testing.T) {
	base := "version: 1\nqueues:\n  \"1\":\n"
	for name, body := range map[string]string{
		"emptyid": "    - {id: \"\", type: expire, time: 2027-01-01T00:00:00Z}\n",
		"dup":     "    - {id: a, type: expire, time: 2027-01-01T00:00:00Z}\n    - {id: a, type: expire, time: 2027-01-01T00:00:00Z}\n",
		"type":    "    - {id: a, type: bogus, time: 2027-01-01T00:00:00Z}\n",
		"time":    "    - {id: a, type: expire, time: nonsense}\n",
		"notime":  "    - {id: a, type: expire}\n",
	} {
		_, err := Parse("t", []byte(base+body))
		assert.Error(t, err, name)
	}
	_, err := Parse("t", []byte(base+"    - {id: a, type: Expire, time: 2027-01-01T00:00:00Z}\n"))
	assert.NoError(t, err)
}

func TestVerificationSeedValidation(t *testing.T) {
	in := "version: 1\ncontacts:\n  - {handle: H, regacc: \"1\", type: PERSON, verification: [{verifiedclaim: [phone], verificationresult: success}]}\n"
	_, err := Parse("t", []byte(in))
	assert.Error(t, err)
}
