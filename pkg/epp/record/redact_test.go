//go:build unit

package record

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hdr = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`

func redactAt(t *testing.T, level Level, warn func(string), docs ...string) []string {
	t.Helper()
	r := NewRedactor(level, warn)
	var out []string
	for _, d := range docs {
		b, err := r.Redact([]byte(d))
		require.NoError(t, err)
		out = append(out, string(b))
	}
	return out
}

func TestRedactPrefixForms(t *testing.T) {
	forms := []string{
		hdr + `<command><create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example.com</domain:name><domain:authInfo><domain:pw>S3</domain:pw></domain:authInfo></domain:create></create></command></epp>`,
		hdr + `<command><create><d:create xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>a.example.com</d:name><d:authInfo><d:pw>S3</d:pw></d:authInfo></d:create></create></command></epp>`,
		hdr + `<command><create><create xmlns="urn:ietf:params:xml:ns:domain-1.0"><name>a.example.com</name><authInfo><pw>S3</pw></authInfo></create></create></command></epp>`,
	}
	for _, f := range forms {
		out := redactAt(t, LevelStrict, nil, f)[0]
		assert.NotContains(t, out, "S3")
		assert.Contains(t, out, "REDACTED-1")
		assert.Contains(t, out, "a.example.com")
	}
}

func TestRedactUnknownNamespace(t *testing.T) {
	var warns []string
	doc := hdr + `<command><extension><x:a xmlns:x="urn:example:secret-1.0" k="v"><x:b>leak</x:b><x:b>leak2</x:b></x:a></extension></command></epp>`
	out := redactAt(t, LevelStrict, func(s string) { warns = append(warns, s) }, doc)[0]
	assert.Equal(t, hdr+`<command><extension><x:a xmlns:x="urn:example:secret-1.0" k="REDACTED"><x:b>REDACTED</x:b><x:b>REDACTED</x:b></x:a></extension></command></epp>`, out)
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "urn:example:secret-1.0")

	warns = nil
	out = redactAt(t, LevelStrict, func(s string) { warns = append(warns, s) },
		hdr+`<extension><n:g xmlns:n="urn:ietf:params:xml:ns:nsgroup-1.1">leak</n:g></extension></epp>`)[0]
	assert.NotContains(t, out, "leak")
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "known but not modelled")
}

func TestRedactUnlistedElement(t *testing.T) {
	var warns []string
	out := redactAt(t, LevelStrict, func(s string) { warns = append(warns, s) },
		hdr+`<a><domain:frobnicate xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">leak</domain:frobnicate></a></epp>`)[0]
	assert.NotContains(t, out, "leak")
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "unlisted element urn:ietf:params:xml:ns:domain-1.0 frobnicate")
}

func TestRedactContactPII(t *testing.T) {
	doc := hdr + `<c xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>joe</contact:id><contact:name>Jane Q</contact:name><contact:org>Acme</contact:org><contact:street>Main 1</contact:street><contact:city>Town</contact:city><contact:sp>BY</contact:sp><contact:pc>80331</contact:pc><contact:cc>DE</contact:cc><contact:voice x="12">+49.1</contact:voice><contact:fax>+49.2</contact:fax><contact:email>j@x.test</contact:email><contact:clID>reg1</contact:clID><contact:crDate>2026-01-01T00:00:00Z</contact:crDate><contact:msg/></c></epp>`
	r := NewRedactor(LevelStrict, nil)
	b1, err := r.Redact([]byte(doc))
	require.NoError(t, err)
	b2, err := r.Redact([]byte(doc))
	require.NoError(t, err)
	assert.Equal(t, string(b1), string(b2), "equal inputs give equal outputs")
	out := string(b1)
	for _, want := range []string{"c-1", "Person 1", "Org 1", "Street 1", "City 1", ">ST<", ">00000<", ">DE<", `x="1"`, "+1.5550000001", "+1.5550000001", "user1@example.invalid", "r-1", "2026-01-01T00:00:00Z"} {
		assert.Contains(t, out, want)
	}
}

func TestRedactNamesLevel(t *testing.T) {
	doc := hdr + `<c xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>shop.example-corp.com</d:name><d:hostObj>ns1.example-corp.com</d:hostObj><d:hostAddr ip="v4">198.51.100.5</d:hostAddr><d:status s="x">shop.example-corp.com is locked, see ns1.example-corp.com</d:status></c></epp>`
	strict := redactAt(t, LevelStrict, nil, doc)[0]
	assert.Contains(t, strict, "shop.example-corp.com")
	assert.Contains(t, strict, "198.51.100.5")
	names := redactAt(t, LevelNames, nil, doc)[0]
	assert.NotContains(t, names, "example-corp")
	assert.NotContains(t, names, "198.51.100.5")
	assert.Contains(t, names, "<d:name>d1.example.com</d:name>")
	assert.Contains(t, names, "ns1.d1.example.com")
	assert.Contains(t, names, "192.0.2.1")
	assert.Contains(t, names, "d1.example.com is locked, see ns1.d1.example.com")
}

func TestRedactNoneAndComments(t *testing.T) {
	doc := hdr + `<!-- c --><a>x</a></epp>`
	assert.Equal(t, doc, redactAt(t, LevelNone, nil, doc)[0])
	assert.NotContains(t, redactAt(t, LevelStrict, nil, doc)[0], "<!--")
}

func TestRedactMalformed(t *testing.T) {
	_, err := NewRedactor(LevelStrict, nil).Redact([]byte(`<epp><a></epp>`))
	assert.Error(t, err)
}

func TestRedactIdempotentStrict(t *testing.T) {
	doc := hdr + `<c xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>joe</contact:id><contact:name>Jane</contact:name><contact:email>a@b.test</contact:email><contact:pw>zz</contact:pw><contact:clID>reg</contact:clID></c></epp>`
	once := redactAt(t, LevelStrict, nil, doc)[0]
	twice := redactAt(t, LevelStrict, nil, once)[0]
	assert.Equal(t, once, twice)
	assert.False(t, strings.Contains(once, "joe"))
}

func TestRedactID(t *testing.T) {
	r := NewRedactor(LevelNames, nil)
	id, red := r.ID("domain:info", "foo.example.com")
	assert.Equal(t, "d1.example.com", id)
	assert.True(t, red)
	id, red = r.ID("contact:info", "joe")
	assert.Equal(t, "c-1", id)
	assert.True(t, red)
	id, red = r.ID("poll", "")
	assert.Equal(t, "", id)
	assert.False(t, red)
	s := NewRedactor(LevelStrict, nil)
	id, red = s.ID("domain:info", "foo.example.com")
	assert.Equal(t, "foo.example.com", id)
	assert.False(t, red)
}
