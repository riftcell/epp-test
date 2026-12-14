//go:build unit

package record

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validRec = `version: 1
source: import
tool: t
redacted: true
redaction: strict
exchanges:
  - seq: 1
    command: domain:info
    request: "<a/>"
    response: "<b/>"
  - seq: 2
    command: poll
    request: "<a/>"
    response: "<b/>"
`

func TestParse(t *testing.T) {
	rec, err := Parse("r.yaml", []byte(validRec))
	require.NoError(t, err)
	assert.Equal(t, 1, rec.Version)
	assert.Equal(t, SourceImport, rec.Source)
	require.Len(t, rec.Exchanges, 2)
	assert.Equal(t, "poll", rec.Exchanges[1].Command)
}

func TestParseZeroExchanges(t *testing.T) {
	for _, body := range []string{"exchanges: []\n", ""} {
		rec, err := Parse("r", []byte("version: 1\nsource: proxy\ntool: t\nredacted: false\nredaction: none\n"+body))
		require.NoError(t, err)
		assert.Empty(t, rec.Exchanges)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key":  "version: 1\nsource: import\ntool: t\nredacted: true\nredaction: strict\nbogus: 1\n",
		"version":      "version: 2\nsource: import\ntool: t\nredacted: true\nredaction: strict\n",
		"source":       "version: 1\nsource: x\ntool: t\nredacted: true\nredaction: strict\n",
		"level":        "version: 1\nsource: import\ntool: t\nredacted: true\nredaction: x\n",
		"none/true":    "version: 1\nsource: import\ntool: t\nredacted: true\nredaction: none\n",
		"strict/false": "version: 1\nsource: import\ntool: t\nredacted: false\nredaction: strict\n",
	}
	for name, doc := range cases {
		_, err := Parse("r", []byte(doc))
		assert.Error(t, err, name)
	}
	_, err := Parse("r", nil)
	assert.ErrorContains(t, err, "empty recording")
}

func TestParseExchangeErrors(t *testing.T) {
	doc := `version: 1
source: import
tool: t
redacted: true
redaction: strict
exchanges:
  - seq: 0
    command: ""
    request: ""
    response: ""
  - seq: 1
    command: poll
    request: a
    response: b
  - seq: 1
    command: poll
    request: a
    response: b
`
	_, err := Parse("f.yaml", []byte(doc))
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "f.yaml:7: exchange seq 0: seq must be > 0")
	assert.Contains(t, msg, "command is required")
	assert.Contains(t, msg, "request is required")
	assert.Contains(t, msg, "response is required")
	assert.Contains(t, msg, "f.yaml:15: exchange seq 1: duplicate seq")
}

func TestParseLevel(t *testing.T) {
	l, err := ParseLevel("")
	require.NoError(t, err)
	assert.Equal(t, LevelStrict, l)
	_, err = ParseLevel("Strict")
	assert.ErrorContains(t, err, "must be strict, names or none")
}
