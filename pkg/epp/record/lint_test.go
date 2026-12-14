//go:build unit

package record

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lintRec(level Level, req, resp string) *Recording {
	return &Recording{
		Header:    Header{Version: Version, Source: SourceImport, Redacted: level != LevelNone, Redaction: level},
		Exchanges: []Exchange{{Seq: 1, Command: "x", Request: req, Response: resp}},
	}
}

const (
	lintEPPOpen  = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`
	lintContactN = `xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"`
)

func lintReq(inner string) string {
	return lintEPPOpen + `<command><create><contact:create ` + lintContactN + `>` + inner + `</contact:create></create></command></epp>`
}

func rules(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	return out
}

func TestLintClean(t *testing.T) {
	out := recordCanary(t, LevelStrict)
	rec, err := Parse("c", out)
	require.NoError(t, err)
	assert.Empty(t, Lint(rec))
	out = recordCanary(t, LevelNames)
	rec, err = Parse("c", out)
	require.NoError(t, err)
	assert.Empty(t, Lint(rec))
}

func TestLintRules(t *testing.T) {
	cases := []struct {
		name  string
		level Level
		req   string
		resp  string
		rule  string
	}{
		{"header", LevelNone, okResp, okResp, "header-unredacted"},
		{"login", LevelStrict, canaryLoginReq, okResp, "login-frame"},
		{"pw", LevelStrict, lintReq(`<contact:authInfo><contact:pw>secret</contact:pw></contact:authInfo>`), okResp, "pw-not-redacted"},
		{"newpw", LevelStrict, lintEPPOpen + `<command><x><newPW>secret</newPW></x></command></epp>`, okResp, "pw-not-redacted"},
		{"email", LevelStrict, lintReq(`<contact:email>a@real.org</contact:email>`), okResp, "email-not-synthetic"},
		{"phone", LevelStrict, lintReq(`<contact:voice>+49.123</contact:voice>`), okResp, "phone-not-synthetic"},
		{"unknown", LevelStrict, lintEPPOpen + `<command><extension><x:a xmlns:x="urn:nope"><x:b>plain</x:b></x:a></extension></command></epp>`, okResp, "unknown-ns-text"},
		{"name", LevelNames, lintEPPOpen + `<command><create><d:create xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>real.com</d:name></d:create></create></command></epp>`, okResp, "name-not-mapped"},
		{"pem", LevelStrict, okResp, `<!-- -----BEGIN PRIVATE KEY----- -->` + okResp, "pem-block"},
		{"bearer", LevelStrict, okResp, okResp + ` Bearer abcdefghijklmnopqrstuvwxyz`, "bearer-token"},
		{"unparseable", LevelStrict, `<epp`, okResp, "unparseable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := rules(Lint(lintRec(c.level, c.req, c.resp)))
			assert.Contains(t, got, c.rule)
		})
	}
	ok := lintReq(`<contact:email>user1@example.invalid</contact:email><contact:voice>+1.5550000001</contact:voice><contact:authInfo><contact:pw>REDACTED-1</contact:pw></contact:authInfo>`)
	assert.Empty(t, Lint(lintRec(LevelStrict, ok, okResp)))
}

func TestFindingStringHidesValue(t *testing.T) {
	fs := Lint(lintRec(LevelStrict, lintReq(`<contact:authInfo><contact:pw>CANARY-PW-7f3a</contact:pw></contact:authInfo>`), okResp))
	require.Len(t, fs, 1)
	s := fs[0].String()
	assert.NotContains(t, s, "CANARY")
	assert.Equal(t, "seq 1 request: pw-not-redacted at epp/command/create/create/authInfo/pw", s)
	assert.Equal(t, "header: header-unredacted", Finding{Field: "header", Rule: "header-unredacted"}.String())
	var b bytes.Buffer
	b.WriteString(s)
}
