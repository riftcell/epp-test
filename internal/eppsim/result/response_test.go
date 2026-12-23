//go:build unit

package result

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const head = `<?xml version="1.0" encoding="UTF-8" standalone="no"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response>`

func wellFormed(t testing.TB, b []byte) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(string(b)))
	dec.Strict = true
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		require.NoError(t, err, "must be well-formed: %q", b)
	}
}

func TestBuildExactBytes(t *testing.T) {
	got := string(Build(Spec{Code: CodeUseError, ClTRID: "S-1", SvTRID: "mock-1", Value: "domain:info", Reason: "login required"}))
	want := head + `<result code="2002"><msg>Command use error</msg><extValue><value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:undef>domain:info</epp:undef></value><reason>login required</reason></extValue></result><trID><clTRID>S-1</clTRID><svTRID>mock-1</svTRID></trID></response></epp>`
	assert.Equal(t, want, got)
}

func TestBuildNoClTRID(t *testing.T) {
	got := string(Build(Spec{Code: CodeSuccess, SvTRID: "mock-2"}))
	assert.Contains(t, got, `<trID><svTRID>mock-2</svTRID></trID>`)
	assert.NotContains(t, got, "clTRID")
}

func TestBuildEscapesClTRID(t *testing.T) {
	got := string(Build(Spec{Code: CodeSuccess, ClTRID: `a&b<c"`, SvTRID: "m"}))
	assert.Contains(t, got, `<clTRID>a&amp;b&lt;c&#34;</clTRID>`)
	got = string(Build(Spec{Code: CodeSuccess, ClTRID: `a&amp;b`, SvTRID: "m"}))
	assert.Contains(t, got, `<clTRID>a&amp;amp;b</clTRID>`)
}

func TestBuildNoExtValueWithoutReason(t *testing.T) {
	got := string(Build(Spec{Code: CodeUseError, Value: "x", SvTRID: "m"}))
	assert.NotContains(t, got, "extValue")
}

func TestBuildResData(t *testing.T) {
	got := string(Build(Spec{Code: CodeSuccess, SvTRID: "m", ResData: `<x:y xmlns:x="urn:x"/>`}))
	assert.Contains(t, got, `</result><resData><x:y xmlns:x="urn:x"/></resData><trID>`)
}

func TestBuildCapsDetail(t *testing.T) {
	long := strings.Repeat("a", 300)
	got := string(Build(Spec{Code: CodeUseError, Value: long, Reason: long, SvTRID: "m"}))
	assert.Contains(t, got, "<epp:undef>"+strings.Repeat("a", MaxDetailLen)+"</epp:undef>")
	assert.Contains(t, got, "<reason>"+strings.Repeat("a", MaxDetailLen)+"</reason>")
	e := capDetail(strings.Repeat("é", 100))
	assert.LessOrEqual(t, len(e), MaxDetailLen)
	assert.Equal(t, strings.Repeat("é", 64), e)
	wellFormed(t, Build(Spec{Code: CodeUseError, Value: strings.Repeat("é", 100), Reason: "r", SvTRID: "m"}))
}

func TestBuildUnknownCode(t *testing.T) {
	got := string(Build(Spec{Code: 2105, SvTRID: "m"}))
	assert.Contains(t, got, `<result code="2400"><msg>Command failed</msg>`)
}

func FuzzBuild(f *testing.F) {
	f.Add("S-1", "domain:info", "login required")
	f.Add("a&b<c", "", "")
	f.Add("\x00\xff", "]]>", "<x>")
	f.Fuzz(func(t *testing.T, cl, val, reason string) {
		out := Build(Spec{Code: CodeUseError, ClTRID: cl, SvTRID: "mock-1", Value: val, Reason: reason})
		wellFormed(t, out)
		assert.Contains(t, string(out), "<svTRID>mock-1</svTRID>")
	})
}

func TestBuildMsgQ(t *testing.T) {
	out := string(Build(Spec{Code: CodeAckToDequeue, SvTRID: "s", MsgQ: `<msgQ count="1" id="3"/>`, ResData: "<x/>"}))
	assert.Contains(t, out, `</result><msgQ count="1" id="3"/><resData><x/></resData><trID>`)
	out = string(Build(Spec{Code: CodeAckToDequeue, SvTRID: "s", MsgQ: `<msgQ count="1" id="3"/>`}))
	assert.Contains(t, out, `</result><msgQ count="1" id="3"/><trID>`)
}

func TestBuildExt(t *testing.T) {
	out := string(Build(Spec{Code: CodeSuccess, ResData: "<x/>", Ext: "<e:y/>", SvTRID: "S"}))
	assert.Contains(t, out, `</resData><extension><e:y/></extension><trID>`)
}

func TestBuildExtOrderWithMsgQ(t *testing.T) {
	out := string(Build(Spec{Code: CodeSuccess, MsgQ: "<msgQ/>", ResData: "<x/>", Ext: "<e:y/>", SvTRID: "S"}))
	assert.Contains(t, out, `</result><msgQ/><resData><x/></resData><extension><e:y/></extension><trID>`)
}

func TestBuildEmptyExtUnchanged(t *testing.T) {
	s := Spec{Code: CodeSuccess, ResData: "<x/>", ClTRID: "C", SvTRID: "S"}
	out := string(Build(s))
	assert.NotContains(t, out, "<extension>")
	assert.Equal(t, out, string(Build(Spec{Code: CodeSuccess, ResData: "<x/>", ClTRID: "C", SvTRID: "S", Ext: ""})))
}

func TestBuildMsgOverride(t *testing.T) {
	got := string(Build(Spec{Code: CodeCommandFailed, Msg: "Retry later", SvTRID: "m"}))
	assert.Contains(t, got, `<result code="2400"><msg>Retry later</msg>`)

	out := Build(Spec{Code: CodeSuccess, Msg: `a<b&"c`, SvTRID: "m"})
	assert.Contains(t, string(out), `<msg>a&lt;b&amp;&#34;c</msg>`)
	wellFormed(t, out)

	// Empty Msg is byte-identical to the table-driven output.
	plain := string(Build(Spec{Code: CodeUseError, Msg: "", ClTRID: "S-1", SvTRID: "mock-1", Value: "domain:info", Reason: "login required", ResData: "<x/>"}))
	want := head + `<result code="2002"><msg>Command use error</msg><extValue><value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:undef>domain:info</epp:undef></value><reason>login required</reason></extValue></result><resData><x/></resData><trID><clTRID>S-1</clTRID><svTRID>mock-1</svTRID></trID></response></epp>`
	assert.Equal(t, want, plain)

	unknown := string(Build(Spec{Code: 2105, Msg: "Custom", SvTRID: "m"}))
	assert.Contains(t, unknown, `<result code="2400"><msg>Custom</msg>`)
}

func TestBuildEmptyValueHasElementChild(t *testing.T) {
	got := string(Build(Spec{Code: 2003, SvTRID: "mock-1", Reason: "r"}))
	assert.Contains(t, got, `<value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:undef/></value><reason>r</reason>`)
}
