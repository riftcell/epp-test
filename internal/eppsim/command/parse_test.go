//go:build unit

package command

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	xmlDecl = `<?xml version="1.0" encoding="UTF-8"?>`
	eppRoot = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`
	dDecl   = `xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"`
	cDecl   = `xmlns:c="urn:ietf:params:xml:ns:contact-1.0"`
	hDecl   = `xmlns:h="urn:ietf:params:xml:ns:host-1.0"`
)

func wrap(inner string) string {
	return xmlDecl + eppRoot + "<command>" + inner + "</command></epp>"
}

func nestFrame(total int) string {
	var b strings.Builder
	for i := 0; i < total; i++ {
		b.WriteString("<a>")
	}
	for i := 0; i < total; i++ {
		b.WriteString("</a>")
	}
	return b.String()
}

type parseCase struct {
	name string
	in   string
	want Result
}

func parseCases() []parseCase {
	checkDomain := Result{Name: "domain:check", Targets: 2, Names: []string{"a.example", "b.example"}}
	return []parseCase{
		{name: "domain prefix", in: wrap(`<check><domain:check ` + dDecl + `><domain:name>a.example</domain:name><domain:name>b.example</domain:name></domain:check></check>`), want: checkDomain},
		{name: "d prefix", in: wrap(`<check><d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>a.example</d:name><d:name>b.example</d:name></d:check></check>`), want: checkDomain},
		{name: "default ns", in: wrap(`<check><check xmlns="urn:ietf:params:xml:ns:domain-1.0"><name>a.example</name><name>b.example</name></check></check>`), want: checkDomain},
		{name: "prefixed root", in: xmlDecl + `<e:epp xmlns:e="urn:ietf:params:xml:ns:epp-1.0"><e:command><e:check><d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>a.example</d:name><d:name>b.example</d:name></d:check></e:check></e:command></e:epp>`, want: checkDomain},
		{name: "trim", in: wrap(`<check><d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>  a.example </d:name></d:check></check>`), want: Result{Name: "domain:check", Targets: 1, Names: []string{"a.example"}}},
		{name: "entity", in: wrap(`<check><d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>a&amp;b</d:name></d:check></check>`), want: Result{Name: "domain:check", Targets: 1, Names: []string{"a&b"}}},
		{name: "duplicates", in: wrap(`<check><d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>a</d:name><d:name>a</d:name></d:check></check>`), want: Result{Name: "domain:check", Targets: 2, Names: []string{"a", "a"}}},
		{name: "contact check", in: wrap(`<check><c:check ` + cDecl + `><c:id>x1</c:id><c:id>x2</c:id><c:id>x3</c:id></c:check></check>`), want: Result{Name: "contact:check", Targets: 3, Names: []string{"x1", "x2", "x3"}}},
		{name: "host check", in: wrap(`<check><h:check ` + hDecl + `><h:name>ns1.a</h:name><h:name>ns2.a</h:name></h:check></check>`), want: Result{Name: "host:check", Targets: 2, Names: []string{"ns1.a", "ns2.a"}}},
		{name: "domain create", in: wrap(`<create><domain:create ` + dDecl + `><domain:name>a</domain:name></domain:create></create>`), want: Result{Name: "domain:create"}},
		{name: "domain info", in: wrap(`<info><domain:info ` + dDecl + `><domain:name>a</domain:name></domain:info></info>`), want: Result{Name: "domain:info"}},
		{name: "domain update", in: wrap(`<update><domain:update ` + dDecl + `><domain:name>a</domain:name></domain:update></update>`), want: Result{Name: "domain:update"}},
		{name: "domain delete", in: wrap(`<delete><domain:delete ` + dDecl + `><domain:name>a</domain:name></domain:delete></delete>`), want: Result{Name: "domain:delete"}},
		{name: "domain renew", in: wrap(`<renew><domain:renew ` + dDecl + `><domain:name>a</domain:name></domain:renew></renew>`), want: Result{Name: "domain:renew"}},
		{name: "domain transfer", in: wrap(`<transfer op="request"><domain:transfer ` + dDecl + `><domain:name>a</domain:name></domain:transfer></transfer>`), want: Result{Name: "domain:transfer"}},
		{name: "contact create", in: wrap(`<create><c:create ` + cDecl + `><c:id>x</c:id></c:create></create>`), want: Result{Name: "contact:create"}},
		{name: "host info", in: wrap(`<info><h:info ` + hDecl + `><h:name>n</h:name></h:info></info>`), want: Result{Name: "host:info"}},
		{name: "poll", in: wrap(`<poll op="req"/>`), want: Result{Name: "poll"}},
		{name: "login", in: wrap(`<login><clID>u</clID><pw>p</pw></login>`), want: Result{Name: "login"}},
		{name: "logout", in: wrap(`<logout/>`), want: Result{Name: "logout"}},
		{name: "hello", in: xmlDecl + eppRoot + `<hello/></epp>`, want: Result{Name: "hello"}},
		{name: "login no xmlns", in: `<epp><command><login><clID>u</clID></login></command></epp>`, want: Result{Name: "login"}},
		{name: "hello no xmlns", in: `<epp><hello/></epp>`, want: Result{Name: "hello"}},
		{name: "undeclared prefix", in: `<epp><command><info><domain:info><domain:name>a</domain:name></domain:info></info></command></epp>`, want: Result{Legacy: true}},
		{name: "unknown op", in: wrap(`<foo/>`), want: Result{Legacy: true}},
		{name: "op without child", in: wrap(`<check/>`), want: Result{Legacy: true}},
		{name: "non-epp root", in: `<foo/>`, want: Result{Legacy: true}},
		{name: "unterminated", in: `<epp><command><info><domain:info ` + dDecl + `><domain:name>a`, want: Result{Legacy: true}},
		{name: "plain text", in: `hello world`, want: Result{Legacy: true}},
		{name: "empty", in: ``, want: Result{Legacy: true}},
		{name: "charset", in: `<?xml version="1.0" encoding="ISO-8859-1"?>` + eppRoot + `<hello/></epp>`, want: Result{Legacy: true}},
		{name: "doctype", in: xmlDecl + `<!DOCTYPE epp [<!ENTITY x "y">]>` + eppRoot + `<hello/></epp>`, want: Result{Guard: GuardDoctype}},
		{name: "doctype then truncated", in: `<!DOCTYPE epp [<!ENTITY x "y">]><epp><command><info>`, want: Result{Guard: GuardDoctype}},
		{name: "foreign PI", in: xmlDecl + eppRoot + `<?foo bar?><hello/></epp>`, want: Result{Guard: GuardProcInst}},
		{name: "second xml decl", in: xmlDecl + eppRoot + `<?xml version="1.0"?><hello/></epp>`, want: Result{Guard: GuardProcInst}},
		{name: "leading whitespace decl", in: "  \n" + xmlDecl + eppRoot + `<hello/></epp>`, want: Result{Name: "hello"}},
		{name: "no declaration", in: eppRoot + `<hello/></epp>`, want: Result{Name: "hello"}},
		{name: "comment and cdata", in: xmlDecl + eppRoot + `<!-- c --><command><check><d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name><![CDATA[a.example]]></d:name></d:check></check></command></epp>`, want: Result{Name: "domain:check", Targets: 1, Names: []string{"a.example"}}},
		{name: "depth 64", in: nestFrame(64), want: Result{Legacy: true}},
		{name: "depth 65", in: nestFrame(65), want: Result{Guard: GuardDepth}},
	}
}

func legacyView(r Result) Result {
	return Result{Guard: r.Guard, Name: r.Name, Legacy: r.Legacy, Targets: r.Targets, Names: r.Names}
}

func TestParse(t *testing.T) {
	for _, tc := range parseCases() {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, legacyView(Parse([]byte(tc.in))))
		})
	}
}

func TestParseNamespaceFormsIdentical(t *testing.T) {
	cases := parseCases()
	byName := map[string]string{}
	for _, c := range cases {
		byName[c.name] = c.in
	}
	base := Parse([]byte(byName["domain prefix"]))
	assert.Equal(t, base, Parse([]byte(byName["d prefix"])))
	assert.Equal(t, base, Parse([]byte(byName["default ns"])))
	assert.Equal(t, base, Parse([]byte(byName["prefixed root"])))
}

func TestParseMalformed(t *testing.T) {
	for _, in := range []string{
		`<epp><command><info><domain:info ` + dDecl + `><domain:name>a.example`,
		`hello world`, ``, `<foo/>`, nestFrame(64),
		`<?xml version="1.0" encoding="ISO-8859-1"?>` + eppRoot + `<hello/></epp>`,
	} {
		r := Parse([]byte(in))
		assert.Equal(t, Result{Legacy: true, Malformed: true}, r, in)
	}
}

func TestParseNotMalformed(t *testing.T) {
	for _, in := range []string{
		`<epp/>`, wrap(`<foo/>`), wrap(`<check/>`),
		`<epp><command><info><domain:info><domain:name>a</domain:name></domain:info></info><clTRID>U-1</clTRID></command></epp>`,
	} {
		assert.False(t, Parse([]byte(in)).Malformed, in)
	}
}

func TestParseOpObjNSClTRID(t *testing.T) {
	r := Parse([]byte(wrap(`<foo/>`)))
	assert.Equal(t, "foo", r.Op)
	assert.True(t, r.Legacy)
	r = Parse([]byte(wrap(`<check/>`)))
	assert.Equal(t, "check", r.Op)
	assert.Equal(t, "", r.ObjNS)
	r = Parse([]byte(`<epp><command><info><domain:info><domain:name>a</domain:name></domain:info></info><clTRID>U-1</clTRID></command></epp>`))
	assert.Equal(t, "info", r.Op)
	assert.Equal(t, "domain", r.ObjNS)
	assert.Equal(t, "U-1", r.ClTRID)
	assert.True(t, r.Legacy)
	r = Parse([]byte(wrap(`<info><domain:info ` + dDecl + `><domain:name>a</domain:name></domain:info></info>`)))
	assert.Equal(t, "info", r.Op)
	assert.Equal(t, "urn:ietf:params:xml:ns:domain-1.0", r.ObjNS)
	assert.Equal(t, "domain:info", r.Name)
}

func TestParseClTRID(t *testing.T) {
	assert.Equal(t, "a&b<c", Parse([]byte(wrap(`<logout/><clTRID> a&amp;b&lt;c </clTRID>`))).ClTRID)
	assert.Equal(t, "", Parse([]byte(wrap(`<logout/><clTRID></clTRID>`))).ClTRID)
	assert.Equal(t, "", Parse([]byte(wrap(`<logout/><extension><x:e xmlns:x="urn:x"><clTRID>X</clTRID></x:e></extension>`))).ClTRID)
}

func TestParsePoll(t *testing.T) {
	r := Parse([]byte(wrap(`<poll op="ack" msgID="12"/>`)))
	assert.Equal(t, "poll", r.Name)
	assert.Equal(t, "ack", r.PollOp)
	assert.Equal(t, "12", r.MsgID)
	r = Parse([]byte(wrap(`<poll op="req"/>`)))
	assert.Equal(t, "req", r.PollOp)
	assert.Equal(t, "", r.MsgID)
}

const infoOp = `<info><domain:info ` + dDecl + `><domain:name>a</domain:name></domain:info></info>`

func extFrame() string {
	return wrap(infoOp + `<extension><a:x xmlns:a="urn:ext:a-1.0"/><b:y xmlns:b="urn:ext:b-1.0"/><a:z xmlns:a="urn:ext:a-1.0"/></extension>`)
}

func TestParseExtNS(t *testing.T) {
	assert.Equal(t, []string{"urn:ext:a-1.0", "urn:ext:b-1.0"}, Parse([]byte(extFrame())).ExtNS)
	var b strings.Builder
	for i := 0; i < 70; i++ {
		fmt.Fprintf(&b, `<x xmlns="urn:ext:%d"/>`, i)
	}
	assert.Len(t, Parse([]byte(wrap(infoOp+`<extension>`+b.String()+`</extension>`))).ExtNS, MaxListEntries)
}

func TestParseGuardZeroFields(t *testing.T) {
	r := Parse([]byte(xmlDecl + `<!DOCTYPE epp []>` + eppRoot + `</epp>`))
	assert.Equal(t, Result{Guard: GuardDoctype}, r)
}

const loginFrame = `<login><clID> reg-a </clID><pw>pw1</pw><newPW>pw2</newPW><options><version>1.0</version><lang>en</lang></options>` +
	`<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI><objURI>urn:ietf:params:xml:ns:host-1.0</objURI>` +
	`<svcExtension><extURI>urn:ietf:params:xml:ns:secDNS-1.1</extURI></svcExtension></svcs></login><clTRID>L-1</clTRID>`

func TestParseLogin(t *testing.T) {
	r := Parse([]byte(wrap(loginFrame)))
	assert.Equal(t, "login", r.Name)
	assert.Equal(t, "L-1", r.ClTRID)
	assert.Equal(t, &Login{
		ClID: "reg-a", PW: "pw1", NewPW: "pw2", Version: "1.0", Lang: "en",
		ObjURIs: []string{"urn:ietf:params:xml:ns:domain-1.0", "urn:ietf:params:xml:ns:host-1.0"},
		ExtURIs: []string{"urn:ietf:params:xml:ns:secDNS-1.1"},
	}, r.Login)
}

func TestParseLoginMinimal(t *testing.T) {
	r := Parse([]byte(wrap(`<login><clID>u</clID><pw>p</pw></login>`)))
	assert.Equal(t, &Login{ClID: "u", PW: "p"}, r.Login)
}

func TestParseLoginPHP(t *testing.T) {
	in := `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login>
<clID>any-user</clID><pw>any-password</pw>
<options><version>1.0</version><lang>en</lang></options>
<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs>
</login><clTRID>php-1</clTRID></command></epp>`
	r := Parse([]byte(in))
	assert.Equal(t, &Login{ClID: "any-user", PW: "any-password", Version: "1.0", Lang: "en",
		ObjURIs: []string{"urn:ietf:params:xml:ns:domain-1.0"}}, r.Login)
	assert.Equal(t, "php-1", r.ClTRID)
}

func TestParseLoginEntityDecoded(t *testing.T) {
	r := Parse([]byte(wrap(`<login><clID>u</clID><pw>a&amp;b</pw></login>`)))
	assert.Equal(t, "a&b", r.Login.PW)
}

func TestParseLoginCap(t *testing.T) {
	r := Parse([]byte(wrap(`<login><clID>u</clID><pw>p</pw><svcs>` + strings.Repeat(`<objURI>x</objURI>`, 70) + `</svcs></login>`)))
	assert.Len(t, r.Login.ObjURIs, MaxListEntries)
	assert.Nil(t, Parse([]byte(wrap(`<logout/>`))).Login)
}

func TestGuardString(t *testing.T) {
	assert.Equal(t, "none", GuardNone.String())
	assert.Equal(t, "doctype", GuardDoctype.String())
	assert.Equal(t, "processing-instruction", GuardProcInst.String())
	assert.Equal(t, "depth", GuardDepth.String())
}

func FuzzParse(f *testing.F) {
	for _, tc := range parseCases() {
		f.Add([]byte(tc.in))
	}
	f.Add([]byte(wrap(loginFrame)))
	f.Add([]byte(wrap(`<info><domain:info ` + dDecl + `><domain:name hosts="all">a.example</domain:name></domain:info></info>`)))
	f.Add([]byte(wrap(`<create><c:create ` + cDecl + `><c:id>x</c:id><c:email>e@x</c:email></c:create></create>`)))
	f.Add([]byte(extFrame()))
	f.Add([]byte(`hello world`))
	f.Add([]byte(`<epp/>`))
	f.Add([]byte(wrap(`<poll op="ack" msgID="1"/>`)))
	f.Add([]byte{0xff, 0xfe})
	f.Add([]byte(nestFrame(70)))

	f.Fuzz(func(t *testing.T, data []byte) {
		res := Parse(data)

		if res.Guard != GuardNone {
			if res.Name != "" || res.Legacy || res.Targets != 0 || res.Names != nil ||
				res.Malformed || res.Op != "" || res.ObjNS != "" || res.ClTRID != "" ||
				res.PollOp != "" || res.MsgID != "" || res.ExtNS != nil || res.Login != nil {
				t.Fatalf("guard %v with classification: %+v", res.Guard, res)
			}
			return
		}
		if res.Malformed && (!res.Legacy || res.Name != "" || res.Op != "" || res.ClTRID != "" || res.Login != nil || res.ExtNS != nil) {
			t.Fatalf("malformed with fields: %+v", res)
		}
		if (res.Login != nil) != (res.Name == "login") {
			t.Fatalf("login presence mismatch: %+v", res)
		}
		if len(res.ExtNS) > MaxListEntries {
			t.Fatalf("ExtNS over cap: %d", len(res.ExtNS))
		}
		if res.Login != nil && (len(res.Login.ObjURIs) > MaxListEntries || len(res.Login.ExtURIs) > MaxListEntries) {
			t.Fatalf("login lists over cap: %+v", res.Login)
		}
		if res.Legacy && (res.Name != "" || res.Targets != 0 || res.Names != nil) {
			t.Fatalf("legacy with classification: %+v", res)
		}
		switch res.Name {
		case "", "login", "logout", "hello":
		default:
			if !IsCommandName(res.Name) {
				t.Fatalf("unexpected name %q", res.Name)
			}
		}
		if res.Name == "" && res.ObjID != "" {
			t.Fatal("ObjID without Name")
		}
		if res.Targets != len(res.Names) {
			t.Fatalf("targets %d != len(names) %d", res.Targets, len(res.Names))
		}
		if res.Targets > 0 && !strings.HasSuffix(res.Name, ":check") {
			t.Fatalf("targets on non-check %q", res.Name)
		}
	})
}

func TestParseTransferOp(t *testing.T) {
	body := func(attr, inner string) string {
		return wrap(`<transfer` + attr + `>` + inner + `</transfer>`)
	}
	dom := `<domain:transfer xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name></domain:transfer>`
	r := Parse([]byte(body(` op="approve"`, dom)))
	assert.Equal(t, "domain:transfer", r.Name)
	assert.Equal(t, "approve", r.TransferOp)
	assert.Equal(t, "", r.PollOp)
	r = Parse([]byte(body("", dom)))
	assert.Equal(t, "", r.TransferOp)
	con := `<contact:transfer xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>c1</contact:id></contact:transfer>`
	r = Parse([]byte(body(` op="query"`, con)))
	assert.Equal(t, "query", r.TransferOp)
	r = Parse([]byte(wrap(`<poll op="req"/>`)))
	assert.Equal(t, "", r.TransferOp)
}

func TestParseObjID(t *testing.T) {
	dom := func(op, inner string) string {
		return wrap(`<` + op + `><domain:` + op + ` ` + dDecl + `>` + inner + `</domain:` + op + `></` + op + `>`)
	}
	cases := []struct {
		name, in, want string
	}{
		{"domain create trimmed", dom("create", `<domain:name> a.example </domain:name>`), "a.example"},
		{"domain info attr", dom("info", `<domain:name hosts="all">a.example</domain:name>`), "a.example"},
		{"domain update chg", dom("update", `<domain:name>a.example</domain:name><domain:chg><domain:registrant>r</domain:registrant></domain:chg>`), "a.example"},
		{"domain delete", dom("delete", `<domain:name>a.example</domain:name>`), "a.example"},
		{"domain renew", dom("renew", `<domain:name>a.example</domain:name><domain:curExpDate>2030-01-01</domain:curExpDate>`), "a.example"},
		{"domain transfer", wrap(`<transfer op="request"><domain:transfer ` + dDecl + `><domain:name>a.example</domain:name></domain:transfer></transfer>`), "a.example"},
		{"contact create nested", wrap(`<create><c:create ` + cDecl + `><c:id>x1</c:id><c:postalInfo><c:name>N</c:name></c:postalInfo></c:create></create>`), "x1"},
		{"contact info", wrap(`<info><c:info ` + cDecl + `><c:id>x2</c:id></c:info></info>`), "x2"},
		{"contact delete", wrap(`<delete><c:delete ` + cDecl + `><c:id>x3</c:id></c:delete></delete>`), "x3"},
		{"contact transfer", wrap(`<transfer op="query"><c:transfer ` + cDecl + `><c:id>x4</c:id></c:transfer></transfer>`), "x4"},
		{"host update chg", wrap(`<update><h:update ` + hDecl + `><h:name>old.a</h:name><h:chg><h:name>new.a</h:name></h:chg></h:update></update>`), "old.a"},
		{"alt prefix", wrap(`<info><d:info xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>a.example</d:name></d:info></info>`), "a.example"},
		{"default ns", wrap(`<info><info xmlns="urn:ietf:params:xml:ns:domain-1.0"><name>a.example</name></info></info>`), "a.example"},
		{"entity", dom("info", `<domain:name>a&amp;b.example</domain:name>`), "a&b.example"},
		{"domain check", wrap(`<check><domain:check ` + dDecl + `><domain:name>a.example</domain:name></domain:check></check>`), ""},
		{"poll", wrap(`<poll op="req"/>`), ""},
		{"hello", xmlDecl + eppRoot + `<hello/></epp>`, ""},
		{"login", wrap(`<login><clID>u</clID><pw>p</pw></login>`), ""},
		{"logout", wrap(`<logout/>`), ""},
		{"wrong ns", dom("info", `<foo:name xmlns:foo="urn:x">a.example</foo:name>`), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Parse([]byte(tc.in)).ObjID)
		})
	}
	r := Parse([]byte(wrap(`<check><domain:check ` + dDecl + `><domain:name>a.example</domain:name></domain:check></check>`)))
	assert.Equal(t, []string{"a.example"}, r.Names)
}
