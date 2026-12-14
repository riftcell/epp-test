//go:build unit

package fixture

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withMsg(msg string) string {
	return "version: 1\nfixtures:\n  - name: f\n    respond:\n      code: 1000\n      msg: '" + msg + "'\n"
}

func TestTemplateOK(t *testing.T) {
	for _, m := range []string{`id {{req "id"}} at {{now}}`, `{{clTRID}}`, `{{svTRID}}`, `{{now}}`, `plain`} {
		_, _, err := Parse("m", []byte(withMsg(m)))
		assert.NoError(t, err, m)
	}
}

func TestTemplateErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{`{{nope}}`, `function "nope" not defined`},
		{`{{req "bogus"}}`, `unknown request field "bogus"`},
		{`{{req}}`, "req needs one quoted field name"},
		{`{{req .X}}`, "req needs one quoted field name"},
		{`{{.Foo}}`, "are supported"},
		{`{{$x := 1}}`, "are supported"},
		{`{{if clTRID}}x{{end}}`, "are supported"},
		{`{{range clTRID}}x{{end}}`, "are supported"},
		{`{{template "x"}}`, "are supported"},
		{`{{clTRID | printf "%s"}}`, "are supported"},
		{`{{clTRID "x"}}`, "are supported"},
		{`{{clTRID`, "unclosed action"},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			_, _, err := Parse("m", []byte(withMsg(tc.src)))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Contains(t, err.Error(), `fixture "f"`)
		})
	}
}

func rawFixture(body string) string {
	return "version: 1\nfixtures:\n  - name: f\n    respond:\n      xml: |\n" + indent(body)
}

func indent(s string) string {
	out := ""
	for _, l := range splitLines(s) {
		out += "        " + l + "\n"
	}
	return out
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func TestRawBody(t *testing.T) {
	const ns = `xmlns="urn:ietf:params:xml:ns:epp-1.0"`
	_, _, err := Parse("m", []byte(rawFixture("<epp "+ns+"><response><trID><clTRID>{{clTRID}}</clTRID></trID></response>")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "xml body is not well-formed")

	_, _, err = Parse("m", []byte(rawFixture("<other/>")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "xml body root must be <epp>")

	s, warns, err := Parse("m", []byte(rawFixture("<epp "+ns+"><response><trID><clTRID>x</clTRID></trID></response></epp>")))
	require.NoError(t, err)
	assert.NotNil(t, s)
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "raw body has <trID> but no {{clTRID}} or {{svTRID}}; it is sent verbatim")

	_, warns, err = Parse("m", []byte(rawFixture("<epp:epp xmlns:epp=\"urn:x\"><epp:trID><epp:clTRID>x</epp:clTRID></epp:trID></epp:epp>")))
	require.NoError(t, err)
	assert.Len(t, warns, 1)

	_, warns, err = Parse("m", []byte(rawFixture("<epp "+ns+"><trID><clTRID>{{req \"clTRID\"}}</clTRID></trID></epp>")))
	require.NoError(t, err)
	assert.Empty(t, warns)

	_, warns, err = Parse("m", []byte(rawFixture("<epp "+ns+"><response/></epp>")))
	require.NoError(t, err)
	assert.Empty(t, warns)
}

func TestFragmentsNotWellFormed(t *testing.T) {
	for _, key := range []string{"resData", "extension"} {
		y := "version: 1\nfixtures:\n  - name: f\n    respond:\n      code: 1000\n      " + key + ": '<a><b></a>'\n"
		_, _, err := Parse("m", []byte(y))
		require.Error(t, err, key)
		assert.Contains(t, err.Error(), key+" is not well-formed XML")
	}
}

func TestFileBody(t *testing.T) {
	s, warns, err := LoadFile("testdata/valid.yaml")
	require.NoError(t, err)
	assert.Empty(t, warns)
	assert.NotNil(t, s)

	dir := t.TempDir()
	body, err := os.ReadFile("testdata/body.xml")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "body.xml"), body, 0o600))
	y := "version: 1\nfixtures:\n  - name: f\n    respond:\n      file: body.xml\n"
	p := filepath.Join(dir, "fx.yaml")
	require.NoError(t, os.WriteFile(p, []byte(y), 0o600))
	s, warns, err = LoadFile(p)
	require.NoError(t, err)
	assert.Empty(t, warns)
	require.Equal(t, 1, s.Len())
	assert.NotNil(t, s.fixtures[0].steps[0].raw)

	y = "version: 1\nfixtures:\n  - name: f\n    respond:\n      file: missing.xml\n"
	require.NoError(t, os.WriteFile(p, []byte(y), 0o600))
	_, _, err = LoadFile(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `fixture "f"`)
	assert.Contains(t, err.Error(), "read file")

	_, _, err = Parse("m", []byte(y))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "file: needs a fixture file path (not available for in-memory fixtures)")
}

func TestLiteralBraceEscape(t *testing.T) {
	const ns = `xmlns="urn:ietf:params:xml:ns:epp-1.0"`
	body := `<epp ` + ns + `><response><msg>{{"{{"}}svTRID}} {{"{{"}}now}}</msg></response></epp>`
	s, _, err := NewRawSet("t", []RawFixture{{Name: "a", Command: "poll", Steps: []string{body}}})
	require.NoError(t, err)
	sel, ok := s.Select(Request{Command: "poll"}, NewCounters(), "")
	require.True(t, ok)
	r, err := sel.Render(Env{ClTRID: "c", SvTRID: func() string { return "SV" }})
	require.NoError(t, err)
	assert.Contains(t, string(r.Raw), "{{svTRID}} {{now}}")
	assert.NotContains(t, string(r.Raw), "SV")

	for _, bad := range []string{`{{"x"}}`, `{{print "a"}}`, `{{.}}`, `{{if 1}}{{end}}`} {
		_, _, err := Parse("m", []byte(withMsg(bad)))
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "are supported", bad)
	}
}
