//go:build unit

package fixture

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadValid(t *testing.T) {
	s, warns, err := LoadFile("testdata/valid.yaml")
	require.NoError(t, err)
	assert.Empty(t, warns)
	assert.Equal(t, 5, s.Len())
	assert.True(t, s.HasEffect())
	assert.True(t, s.UsesLogin())
	sum := s.Summary()
	require.Len(t, sum, 5)
	assert.Contains(t, sum[0], `fixture "retry": command=domain:create object=domain id=*.example login=- occurrence=- extensions=1 responses=2 (sequence) effect=none`)
	assert.Contains(t, sum[2], "occurrence=2")
	assert.Contains(t, sum[2], "effect=core")
	assert.Contains(t, sum[1], "responses=1 (repeat)")
}

func TestSummaryFormat(t *testing.T) {
	s, _, err := Parse("m", []byte("version: 1\nfixtures:\n  - name: retry\n    match: {command: domain:create}\n    responses:\n      - code: 2400\n      - code: 2400\n"))
	require.NoError(t, err)
	assert.Equal(t, []string{`fixture "retry": command=domain:create object=- id=- login=- occurrence=- extensions=0 responses=2 (sequence) effect=none`}, s.Summary())
	assert.False(t, s.HasEffect())
	assert.False(t, s.UsesLogin())
}

// one wraps a single fixture body (indented under the fixture) in a valid file.
func one(body string) string {
	return "version: 1\nfixtures:\n  - name: f\n" + body
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"unknown match key", one("    match: {cmd: domain:create}\n    respond: {code: 1000}\n"), "field cmd not found"},
		{"unknown top key", "version: 1\nfixture: []\n", "field fixture not found"},
		{"unquoted template", one("    respond:\n      code: 1000\n      msg: {{clTRID}}\n"), "quote template expressions"},
		{"empty", "", "m: empty fixture file"},
		{"version 2", "version: 2\nfixtures:\n  - name: a\n", "version must be 1"},
		{"no version", "fixtures:\n  - name: a\n", "version must be 1"},
		{"no fixtures", "version: 1\nfixtures: []\n", "no fixtures"},
		{"login", one("    match: {command: login}\n    respond: {code: 1000}\n"), "stay core-owned"},
		{"logout", one("    match: {command: logout}\n    respond: {code: 1000}\n"), "stay core-owned"},
		{"hello", one("    match: {command: hello}\n    respond: {code: 1000}\n"), "stay core-owned"},
		{"unknown command", one("    match: {command: \"domain:frobnicate\"}\n    respond: {code: 1000}\n"), "matches no command"},
		{"bad cmd pattern", one("    match: {command: \"[a\"}\n    respond: {code: 1000}\n"), "bad pattern"},
		{"bad object", one("    match: {object: zone}\n    respond: {code: 1000}\n"), "object must be domain, contact or host"},
		{"object mismatch", one("    match: {object: host, command: \"domain:create\"}\n    respond: {code: 1000}\n"), "never matches"},
		{"object poll", one("    match: {object: domain, command: poll}\n    respond: {code: 1000}\n"), "never matches"},
		{"bad id", one("    match: {id: \"[x\"}\n    respond: {code: 1000}\n"), "bad pattern"},
		{"id poll", one("    match: {id: x, command: poll}\n    respond: {code: 1000}\n"), "poll has no object id"},
		{"occurrence 0", one("    match: {occurrence: 0}\n    respond: {code: 1000}\n"), "occurrence must be >= 1"},
		{"occurrence seq", one("    match: {occurrence: 2}\n    responses: [{code: 1000}, {code: 1000}]\n"), "occurrence cannot be combined with a multi-step responses sequence"},
		{"empty ext", one("    match: {extensions: [\"\"]}\n    respond: {code: 1000}\n"), "empty extension URI"},
		{"effect", one("    effect: apply\n    respond: {code: 1000}\n"), "effect must be core"},
		{"both", one("    respond: {code: 1000}\n    responses: [{code: 1000}]\n"), "exactly one of respond or responses"},
		{"neither", one("    match: {command: poll}\n"), "exactly one of respond or responses"},
		{"empty responses", one("    responses: []\n"), "exactly one of respond or responses"},
		{"code and xml", one("    respond: {code: 1000, xml: \"<epp/>\"}\n"), "exactly one of code, xml or file"},
		{"no body", one("    respond: {delay: 1s}\n"), "exactly one of code, xml or file"},
		{"msg with xml", one("    respond: {xml: \"<epp/>\", msg: hi}\n"), "msg, resData and extension need code"},
		{"unknown code", one("    respond: {code: 1999}\n"), "unknown result code 1999"},
		{"bad delay", one("    respond: {code: 1000, delay: soon}\n"), "bad delay"},
		{"negative delay", one("    respond: {code: 1000, delay: -1s}\n"), "delay must be >= 0"},
		{"missing name", "version: 1\nfixtures:\n  - name: a\n    respond: {code: 1000}\n  - respond: {code: 1000}\n", "fixture #2"},
		{"duplicate", "version: 1\nfixtures:\n  - name: a\n    respond: {code: 1000}\n  - name: a\n    respond: {code: 1000}\n", "duplicate fixture name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _, err := Parse("m", []byte(tc.yaml))
			require.Error(t, err)
			assert.Nil(t, s)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestUnknownKeyHasLine(t *testing.T) {
	_, _, err := Parse("m", []byte(one("    match: {cmd: domain:create}\n    respond: {code: 1000}\n")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "line")
	assert.True(t, strings.HasPrefix(err.Error(), "m: "))
}

func TestAllErrorsReportedWithLocation(t *testing.T) {
	y := "version: 1\nfixtures:\n  - name: a\n    effect: apply\n    respond: {code: 1000}\n  - name: b\n    respond: {code: 1999}\n"
	_, _, err := Parse("m", []byte(y))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `m:3: fixture "a": effect must be core`)
	assert.Contains(t, err.Error(), `m:6: fixture "b": response 1: unknown result code 1999`)
}

func TestLoadFileMissing(t *testing.T) {
	_, _, err := LoadFile("testdata/nope.yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read fixtures")
}

func TestRequestFieldsCopy(t *testing.T) {
	a := RequestFields()
	a[0] = "zzz"
	assert.Equal(t, "id", RequestFields()[0])
}
