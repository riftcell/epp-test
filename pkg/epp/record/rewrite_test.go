//go:build unit

package record

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	nsDomain  = "urn:ietf:params:xml:ns:domain-1.0"
	nsContact = "urn:ietf:params:xml:ns:contact-1.0"
)

var rewriteDocs = map[string]string{
	"prefixed": `<?xml version="1.0"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><domain:create xmlns:domain="` + nsDomain + `"><domain:name>example.com</domain:name><domain:authInfo><domain:pw>secret</domain:pw></domain:authInfo></domain:create></create></command></epp>`,
	"alt":      `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><d:pw xmlns:d="` + nsDomain + `">secret</d:pw></epp>`,
	"default":  "<epp xmlns=\"urn:ietf:params:xml:ns:epp-1.0\">\n  <contact xmlns=\"" + nsContact + "\">\n    <pw>secret</pw>\n  </contact>\n</epp>",
}

func TestRewriteIdentity(t *testing.T) {
	for name, doc := range rewriteDocs {
		got, err := Rewriter{}.Apply([]byte(doc))
		require.NoError(t, err, name)
		assert.Equal(t, doc, string(got), name)
		got, err = Rewriter{
			Text: func([]xml.Name, string) (string, bool) { return "", false },
			Attr: func([]xml.Name, xml.Name, string) (string, bool) { return "", false },
		}.Apply([]byte(doc))
		require.NoError(t, err, name)
		assert.Equal(t, doc, string(got), name)
	}
}

func TestRewriteText(t *testing.T) {
	rw := Rewriter{Text: func(p []xml.Name, _ string) (string, bool) {
		if p[len(p)-1] == (xml.Name{Space: nsDomain, Local: "pw"}) {
			return "XXX", true
		}
		return "", false
	}}
	got, err := rw.Apply([]byte(rewriteDocs["prefixed"]))
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(rewriteDocs["prefixed"], ">secret<", ">XXX<", 1), string(got))
	got, err = rw.Apply([]byte(rewriteDocs["alt"]))
	require.NoError(t, err)
	assert.Contains(t, string(got), "<d:pw")
	assert.Contains(t, string(got), ">XXX</d:pw>")
}

func TestRewriteDefaultNamespacePath(t *testing.T) {
	var seen []xml.Name
	var texts []string
	_, err := Rewriter{Text: func(p []xml.Name, v string) (string, bool) {
		seen = append(seen, p[len(p)-1])
		texts = append(texts, v)
		return "", false
	}}.Apply([]byte(rewriteDocs["default"]))
	require.NoError(t, err)
	assert.Equal(t, []xml.Name{{Space: nsContact, Local: "pw"}}, seen)
	assert.Equal(t, []string{"secret"}, texts)
}

func TestRewriteSplitText(t *testing.T) {
	doc := `<a>x<![CDATA[y<z]]>&amp;w</a>`
	var got string
	out, err := Rewriter{Text: func(_ []xml.Name, v string) (string, bool) {
		got = v
		return "a<b&c", true
	}}.Apply([]byte(doc))
	require.NoError(t, err)
	assert.Equal(t, "xy<z&w", got)
	assert.Equal(t, `<a>a&lt;b&amp;c</a>`, string(out))
}

func TestRewriteWhitespaceNotReported(t *testing.T) {
	calls := 0
	doc := "<a>\n  <b/>\n  <c>v</c>\n</a>"
	out, err := Rewriter{Text: func([]xml.Name, string) (string, bool) { calls++; return "", false }}.Apply([]byte(doc))
	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	assert.Equal(t, doc, string(out))
}

func TestRewriteAttr(t *testing.T) {
	doc := `<x:report xmlns:x="urn:x" receivedDate="2026-01-01" clID='abc'/>`
	var names []xml.Name
	out, err := Rewriter{Attr: func(_ []xml.Name, a xml.Name, _ string) (string, bool) {
		names = append(names, a)
		if a.Local == "clID" {
			return "p'1", true
		}
		return "", false
	}}.Apply([]byte(doc))
	require.NoError(t, err)
	assert.Equal(t, `<x:report xmlns:x="urn:x" receivedDate="2026-01-01" clID='p&#39;1'/>`, string(out))
	assert.Contains(t, names, xml.Name{Space: "xmlns", Local: "x"})
}

func TestRewriteComments(t *testing.T) {
	doc := `<!-- top --><a><!-- secret -->v</a>`
	out, err := Rewriter{DropComments: true}.Apply([]byte(doc))
	require.NoError(t, err)
	assert.Equal(t, `<a>v</a>`, string(out))
	out, err = Rewriter{}.Apply([]byte(doc))
	require.NoError(t, err)
	assert.Equal(t, doc, string(out))
}

func TestRewriteFailClosed(t *testing.T) {
	deep := strings.Repeat("<a>", 65) + strings.Repeat("</a>", 65)
	cases := map[string]string{
		"doctype":    `<!DOCTYPE a [<!ENTITY x "y">]><a>&x;</a>`,
		"later PI":   `<a><?pi x?></a>`,
		"late xml":   ` <?xml version="1.0"?><a/>`,
		"deep":       deep,
		"unclosed":   `<a><b></a>`,
		"unclosed 2": `<a>`,
		"malformed":  `<a`,
		"empty":      ``,
	}
	for name, doc := range cases {
		out, err := Rewriter{}.Apply([]byte(doc))
		assert.Error(t, err, name)
		assert.Nil(t, out, name)
	}
	_, err := Rewriter{}.Apply([]byte(strings.Repeat("<a>", 64) + strings.Repeat("</a>", 64)))
	assert.NoError(t, err)
}

func FuzzRewriteIdentity(f *testing.F) {
	for _, d := range rewriteDocs {
		f.Add([]byte(d))
	}
	f.Add([]byte(`<a x='1' y="2"><!-- c --><![CDATA[z]]></a>`))
	f.Fuzz(func(t *testing.T, doc []byte) {
		out, err := Rewriter{}.Apply(doc)
		if err != nil {
			return
		}
		if string(out) != string(doc) {
			t.Fatalf("identity violated:\n in: %q\nout: %q", doc, out)
		}
	})
}
