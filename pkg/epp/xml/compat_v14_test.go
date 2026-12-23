//go:build unit

package xml_test

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
)

// updateXMLCompat regenerates the v1.4.0 XML corpus. It exists only to create
// the corpus once, while the tree still matches v1.4.0 byte for byte. The
// committed goldens are the oracle for the XML library swap and are never
// regenerated afterwards.
var updateXMLCompat = flag.Bool("update-xml-compat", false, "regenerate the v1.4.0 XML corpus (one-time use)")

const corpusDir = "testdata/compat/v1.4.0"

func ptr[T any](v T) *T { return &v }

func ds(tag int) eppxml.SecDNSDSData {
	return eppxml.SecDNSDSData{KeyTag: tag, Alg: 13, DigestType: 2, Digest: "49FD46E6C4B45C55D4AC"}
}

func postal() eppxml.ContactPostalInfo {
	return eppxml.ContactPostalInfo{
		Type: "int", Name: "John Doe", Org: "Example Inc",
		Addr: eppxml.ContactAddr{Street: []string{"123 Main St", "Suite 4"}, City: "Vienna", SP: "W", PC: "1010", CC: "AT"},
	}
}

func domCreate() eppxml.DomainCreateCommand {
	return eppxml.DomainCreateCommand{
		Name: "example.com", Period: &eppxml.Period{Unit: "y", Value: 2},
		Nameservers: []string{"ns1.example.com", "ns2.example.com"},
		Registrant:  "JDOE-1", AuthInfo: &eppxml.AuthInfo{PW: "secret123"},
	}
}

func hostAddrs() []eppxml.HostAddr {
	return []eppxml.HostAddr{{IP: "93.184.216.34", IPVersion: "v4"}, {IP: "2001:db8::1", IPVersion: "v6"}}
}

func report() eppxml.RGPReport {
	return eppxml.RGPReport{
		PreData: "pre", PostData: "post", DelTime: "2026-01-01T00:00:00Z", ResTime: "2026-01-02T00:00:00Z",
		ResReason:  "reason",
		Statements: []eppxml.RGPStatement{{Lang: "en", Value: "statement one"}, {Lang: "en", Value: "statement two"}},
		Other:      "other",
	}
}

// corpusValues returns one fully populated representative value per exported
// struct type of pkg/epp/xml. Every string field is non-empty so namespace
// prefix emission is observable.
func corpusValues() map[string]any {
	chk := &eppxml.DomainCheckCommand{Names: []string{"a.example", "b.example"}}
	cr := domCreate()
	dinfo := eppxml.DomainInfoCommand{Name: eppxml.DomainInfoName{Value: "example.com", Hosts: "all"}}
	dupd := eppxml.DomainUpdateCommand{
		Name: "example.com",
		Add:  &eppxml.DomainUpdateAddRem{Nameservers: []string{"ns3.example.com"}, Statuses: []eppxml.DomainStatus{{S: "clientHold"}}},
		Rem:  &eppxml.DomainUpdateAddRem{Nameservers: []string{"ns1.example.com"}, Statuses: []eppxml.DomainStatus{{S: "clientUpdateProhibited"}}},
		Chg:  &eppxml.DomainUpdateChg{},
	}
	ddel := eppxml.DomainDeleteCommand{Name: "example.com"}
	dren := eppxml.DomainRenewCommand{Name: "example.com", CurExpDate: "2026-01-15", Period: &eppxml.Period{Unit: "y", Value: 1}}
	dxfer := eppxml.DomainTransferCommand{Name: "example.com", AuthInfo: &eppxml.AuthInfo{PW: "secret123"}}
	cchk := eppxml.ContactCheckCommand{IDs: []string{"C1", "C2"}}
	ccr := eppxml.ContactCreateCommand{
		ID: "JDOE-1", PostalInfo: postal(), Voice: "+43.12345678", Fax: "+43.87654321",
		Email: "jdoe@example.com", AuthInfo: eppxml.ContactAuthInfo{PW: "secret123"},
	}
	cinfo := eppxml.ContactInfoCommand{ID: "JDOE-1"}
	cupd := eppxml.ContactUpdateCommand{ID: "JDOE-1", Chg: &eppxml.ContactChange{PostalInfo: ptr(postal()), Email: "new@example.com"}}
	cdel := eppxml.ContactDeleteCommand{ID: "JDOE-1"}
	hchk := eppxml.HostCheckCommand{Names: []string{"ns1.example.com", "ns2.example.com"}}
	hcr := eppxml.HostCreateCommand{Name: "ns1.example.com", Addrs: hostAddrs()}
	hinfo := eppxml.HostInfoCommand{Name: "ns1.example.com"}
	hupd := eppxml.HostUpdateCommand{
		Name: "ns1.example.com",
		Add:  &eppxml.HostUpdateAddRem{Addrs: hostAddrs(), Statuses: []eppxml.HostStatus{{S: "clientUpdateProhibited"}}},
		Rem:  &eppxml.HostUpdateAddRem{Addrs: hostAddrs()[:1], Statuses: []eppxml.HostStatus{{S: "clientDeleteProhibited"}}},
	}
	hdel := eppxml.HostDeleteCommand{Name: "ns1.example.com"}
	rep := report()
	restore := eppxml.RGPRestore{Op: "report", Report: &rep}

	return map[string]any{
		"EPPEnvelope": eppxml.EPPEnvelope{Command: &eppxml.EPPCommand{
			Create: &eppxml.Create{Domain: &cr},
			Extension: &eppxml.RawExtension{Inner: []byte(
				`<secDNS:create xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1"></secDNS:create>`)},
			ClTRID: "CLTRID-1",
		}},
		"EPPCommand": eppxml.EPPCommand{Check: &eppxml.Check{Domain: chk}, ClTRID: "CLTRID-2"},
		"Check":      eppxml.Check{Domain: chk, Contact: &cchk, Host: &hchk},
		"Create":     eppxml.Create{Domain: &cr, Contact: &ccr, Host: &hcr},
		"Info":       eppxml.Info{Domain: &dinfo, Contact: &cinfo, Host: &hinfo},
		"Update":     eppxml.Update{Domain: &dupd, Contact: &cupd, Host: &hupd},
		"Delete":     eppxml.Delete{Domain: &ddel, Contact: &cdel, Host: &hdel},
		"Renew":      eppxml.Renew{Domain: &dren},
		"RawExtension": eppxml.RawExtension{Inner: []byte(
			`<rgp:update xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><rgp:restore op="request"></rgp:restore></rgp:update>`)},
		"EPPResponse": eppxml.EPPResponse{
			Result:    eppxml.Result{Code: 2306, Msg: "Parameter value policy error", Reason: "period out of range"},
			MsgQ:      &eppxml.MsgQ{Count: 3, ID: "msg-001", Msg: "Transfer requested"},
			ResData:   &eppxml.RawResData{Inner: []byte(`<domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"></domain:chkData>`)},
			Extension: &eppxml.RawExtension{Inner: []byte(`<x:y xmlns:x="urn:example:x"></x:y>`)},
		},
		"Result":     eppxml.Result{Code: 1000, Msg: "Command completed successfully", Reason: "because"},
		"RawResData": eppxml.RawResData{Inner: []byte(`<contact:infData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"></contact:infData>`)},
		"MsgQ":       eppxml.MsgQ{Count: 1, ID: "msg-002", Msg: "Domain transferred"},
		"Greeting": eppxml.Greeting{SvID: "EPP Mock Server", SvcMenu: eppxml.SvcMenu{
			Version: []string{"1.0"}, Lang: []string{"en", "de"},
			ObjURI:       []string{"urn:ietf:params:xml:ns:domain-1.0", "urn:ietf:params:xml:ns:contact-1.0"},
			SvcExtension: &eppxml.SvcExtension{ExtURI: []string{"urn:ietf:params:xml:ns:secDNS-1.1"}},
		}},
		"SvcMenu": eppxml.SvcMenu{
			Version: []string{"1.0"}, Lang: []string{"en"}, ObjURI: []string{"urn:ietf:params:xml:ns:host-1.0"},
			SvcExtension: &eppxml.SvcExtension{ExtURI: []string{"urn:ietf:params:xml:ns:rgp-1.0"}},
		},
		"SvcExtension": eppxml.SvcExtension{ExtURI: []string{"urn:ietf:params:xml:ns:secDNS-1.1", "urn:ietf:params:xml:ns:rgp-1.0"}},
		"Login": eppxml.Login{
			ClID: "registrar1", PW: "p4ssw0rd",
			Options: eppxml.LoginOptions{Version: "1.0", Lang: "en"},
			Svcs: eppxml.LoginSvcs{
				ObjURI:       []string{"urn:ietf:params:xml:ns:domain-1.0", "urn:ietf:params:xml:ns:host-1.0"},
				SvcExtension: &eppxml.SvcExtension{ExtURI: []string{"urn:ietf:params:xml:ns:secDNS-1.1"}},
			},
		},
		"LoginOptions": eppxml.LoginOptions{Version: "1.0", Lang: "en"},
		"LoginSvcs": eppxml.LoginSvcs{
			ObjURI:       []string{"urn:ietf:params:xml:ns:domain-1.0"},
			SvcExtension: &eppxml.SvcExtension{ExtURI: []string{"urn:ietf:params:xml:ns:rgp-1.0"}},
		},
		"Logout": eppxml.Logout{},
		"Poll":   eppxml.Poll{Op: "ack", MsgID: "msg-001"},

		"DomainCheckCommand":  *chk,
		"DomainCreateCommand": cr,
		"Period":              eppxml.Period{Unit: "m", Value: 6},
		"AuthInfo":            eppxml.AuthInfo{PW: "secret123"},
		"DomainInfoName":      eppxml.DomainInfoName{Value: "example.com", Hosts: "sub"},
		"DomainInfoCommand":   dinfo,
		"DomainUpdateCommand": dupd,
		"DomainUpdateChg":     eppxml.DomainUpdateChg{},
		"DomainUpdateAddRem": eppxml.DomainUpdateAddRem{
			Nameservers: []string{"ns1.example.com", "ns2.example.com"},
			Statuses:    []eppxml.DomainStatus{{S: "clientHold"}, {S: "clientTransferProhibited"}},
		},
		"DomainStatus":          eppxml.DomainStatus{S: "clientHold"},
		"DomainDeleteCommand":   ddel,
		"DomainRenewCommand":    dren,
		"DomainTransferCommand": dxfer,
		"DomainTransfer":        eppxml.DomainTransfer{Op: "request", Command: dxfer},
		"DomainInfoResponse": eppxml.DomainInfoResponse{
			Name: "example.com", ROID: "EXAMPLE1-COM", Statuses: []eppxml.DomainStatus{{S: "ok"}, {S: "clientHold"}},
			Registrant: "JDOE-1", CrDate: "2024-01-15T10:00:00Z", ExDate: "2026-01-15T10:00:00Z",
		},
		"DomainCheckResult":   eppxml.DomainCheckResult{Name: eppxml.DomainCheckName{Value: "free.com", Avail: true}},
		"DomainCheckName":     eppxml.DomainCheckName{Value: "taken.com", Avail: false},
		"DomainCheckResponse": eppxml.DomainCheckResponse{Results: []eppxml.DomainCheckResult{{Name: eppxml.DomainCheckName{Value: "free.com", Avail: true}}, {Name: eppxml.DomainCheckName{Value: "taken.com"}}}},

		"ContactCheckCommand":  cchk,
		"ContactCreateCommand": ccr,
		"ContactPostalInfo":    postal(),
		"ContactAddr":          postal().Addr,
		"ContactAuthInfo":      eppxml.ContactAuthInfo{PW: "secret123"},
		"ContactInfoCommand":   cinfo,
		"ContactUpdateCommand": cupd,
		"ContactChange":        eppxml.ContactChange{PostalInfo: ptr(postal()), Email: "new@example.com"},
		"ContactDeleteCommand": cdel,
		"ContactStatus":        eppxml.ContactStatus{S: "clientDeleteProhibited"},
		"ContactInfoResponse": eppxml.ContactInfoResponse{
			ID: "JDOE-1", PostalInfo: postal(), Email: "jdoe@example.com",
			Statuses: []eppxml.ContactStatus{{S: "ok"}, {S: "linked"}},
		},

		"HostCheckCommand":  hchk,
		"HostCreateCommand": hcr,
		"HostAddr":          eppxml.HostAddr{IP: "93.184.216.34", IPVersion: "v4"},
		"HostInfoCommand":   hinfo,
		"HostUpdateCommand": hupd,
		"HostUpdateAddRem": eppxml.HostUpdateAddRem{
			Addrs: hostAddrs(), Statuses: []eppxml.HostStatus{{S: "ok"}, {S: "clientUpdateProhibited"}},
		},
		"HostStatus":        eppxml.HostStatus{S: "ok"},
		"HostDeleteCommand": hdel,
		"HostInfoResponse": eppxml.HostInfoResponse{
			Name: "ns1.example.com", Addrs: hostAddrs(), Statuses: []eppxml.HostStatus{{S: "ok"}, {S: "linked"}},
		},

		"SecDNSDSData": ds(12345),
		"SecDNSCreate": eppxml.SecDNSCreate{MaxSigLife: 604800, DSData: []eppxml.SecDNSDSData{ds(12345), ds(54321)}},
		"SecDNSRem":    eppxml.SecDNSRem{All: "true", DSData: []eppxml.SecDNSDSData{ds(1)}},
		"SecDNSAdd":    eppxml.SecDNSAdd{DSData: []eppxml.SecDNSDSData{ds(2), ds(3)}},
		"SecDNSChg":    eppxml.SecDNSChg{MaxSigLife: 3600},
		"SecDNSUpdate": eppxml.SecDNSUpdate{
			Urgent: "true",
			Rem:    &eppxml.SecDNSRem{DSData: []eppxml.SecDNSDSData{ds(1)}},
			Add:    &eppxml.SecDNSAdd{DSData: []eppxml.SecDNSDSData{ds(2)}},
			Chg:    &eppxml.SecDNSChg{MaxSigLife: 7200},
		},
		"SecDNSInfData": eppxml.SecDNSInfData{MaxSigLife: 604800, DSData: []eppxml.SecDNSDSData{ds(12345)}},

		"RGPStatement": eppxml.RGPStatement{Lang: "en", Value: "statement text"},
		"RGPReport":    rep,
		"RGPRestore":   restore,
		"RGPUpdate":    eppxml.RGPUpdate{Restore: restore},
		"RGPStatus":    eppxml.RGPStatus{S: "pendingRestore"},
		"RGPInfData":   eppxml.RGPInfData{Statuses: []eppxml.RGPStatus{{S: "redemptionPeriod"}, {S: "pendingDelete"}}},
		"RGPUpData":    eppxml.RGPUpData{Statuses: []eppxml.RGPStatus{{S: "pendingRestore"}}},
	}
}

// roundTripCase is a response-direction type: a server-style input document is
// unmarshalled into a fresh value of the type, re-marshalled, and compared.
type roundTripCase struct {
	name  string
	input string
	fresh func() any
}

func roundTripCases() []roundTripCase {
	domNS := `xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"`
	conNS := `xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"`
	hostNS := `xmlns:host="urn:ietf:params:xml:ns:host-1.0"`
	return []roundTripCase{
		{"EPPEnvelope", `<epp:epp xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:response><epp:result code="1301"><epp:msg>ack to dequeue</epp:msg></epp:result><epp:msgQ count="2" id="m-9"><epp:msg>queued</epp:msg></epp:msgQ><epp:resData><domain:chkData ` + domNS + `><domain:cd><domain:name avail="1">free.com</domain:name></domain:cd></domain:chkData></epp:resData></epp:response></epp:epp>`,
			func() any { return &eppxml.EPPEnvelope{} }},
		{"Greeting", `<epp:greeting xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:svID>EPP Mock Server</epp:svID><epp:svcMenu><epp:version>1.0</epp:version><epp:lang>en</epp:lang><epp:objURI>urn:ietf:params:xml:ns:domain-1.0</epp:objURI><epp:objURI>urn:ietf:params:xml:ns:contact-1.0</epp:objURI><epp:svcExtension><epp:extURI>urn:ietf:params:xml:ns:secDNS-1.1</epp:extURI></epp:svcExtension></epp:svcMenu></epp:greeting>`,
			func() any { return &eppxml.Greeting{} }},
		{"EPPResponse", `<epp:response xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:result code="2302"><epp:msg>Object exists</epp:msg><epp:extValue><epp:reason>already registered</epp:reason></epp:extValue></epp:result></epp:response>`,
			func() any { return &eppxml.EPPResponse{} }},
		{"Result", `<epp:result xmlns:epp="urn:ietf:params:xml:ns:epp-1.0" code="1000"><epp:msg>Command completed successfully</epp:msg></epp:result>`,
			func() any { return &eppxml.Result{} }},
		{"MsgQ", `<epp:msgQ xmlns:epp="urn:ietf:params:xml:ns:epp-1.0" count="5" id="msg-77"><epp:msg>Transfer requested for example.com</epp:msg></epp:msgQ>`,
			func() any { return &eppxml.MsgQ{} }},
		{"DomainInfoResponse", `<domain:infData ` + domNS + `><domain:name>example.com</domain:name><domain:roid>EXAMPLE1-COM</domain:roid><domain:status s="ok"/><domain:status s="clientHold"/><domain:registrant>JDOE-1</domain:registrant><domain:crDate>2024-01-15T10:00:00Z</domain:crDate><domain:exDate>2026-01-15T10:00:00Z</domain:exDate></domain:infData>`,
			func() any { return &eppxml.DomainInfoResponse{} }},
		{"DomainCheckResponse", `<domain:chkData ` + domNS + `><domain:cd><domain:name avail="1">free.com</domain:name></domain:cd><domain:cd><domain:name avail="0">taken.com</domain:name></domain:cd></domain:chkData>`,
			func() any { return &eppxml.DomainCheckResponse{} }},
		{"ContactInfoResponse", `<contact:infData ` + conNS + `><contact:id>JDOE-1</contact:id><contact:status s="ok"/><contact:postalInfo type="int"><contact:name>John Doe</contact:name><contact:org>Example Inc</contact:org><contact:addr><contact:street>123 Main St</contact:street><contact:city>Vienna</contact:city><contact:cc>AT</contact:cc></contact:addr></contact:postalInfo><contact:email>jdoe@example.com</contact:email></contact:infData>`,
			func() any { return &eppxml.ContactInfoResponse{} }},
		{"HostInfoResponse", `<host:infData ` + hostNS + `><host:name>ns1.example.com</host:name><host:status s="ok"/><host:addr ip="v4">93.184.216.34</host:addr><host:addr ip="v6">2001:db8::1</host:addr></host:infData>`,
			func() any { return &eppxml.HostInfoResponse{} }},
		{"SecDNSInfData", `<secDNS:infData xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1"><secDNS:maxSigLife>604800</secDNS:maxSigLife><secDNS:dsData><secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>13</secDNS:alg><secDNS:digestType>2</secDNS:digestType><secDNS:digest>49FD46E6C4B45C55D4AC</secDNS:digest></secDNS:dsData></secDNS:infData>`,
			func() any { return &eppxml.SecDNSInfData{} }},
		{"RGPInfData", `<rgp:infData xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><rgp:rgpStatus s="redemptionPeriod"/><rgp:rgpStatus s="pendingDelete"/></rgp:infData>`,
			func() any { return &eppxml.RGPInfData{} }},
		{"RGPUpData", `<rgp:upData xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><rgp:rgpStatus s="pendingRestore"/></rgp:upData>`,
			func() any { return &eppxml.RGPUpData{} }},
	}
}

// encoderPathFrame builds a hook-style extension through NewEncoder and
// EncodeToken, the second marshalling path the registrar adapters use.
func encoderPathFrame(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := nbioxml.NewEncoder(&buf)
	root := nbioxml.StartElement{Name: nbioxml.Name{Space: "urn:ietf:params:xml:ns:contact-ext-1.3", Local: "contact-ext:create"}}
	typ := nbioxml.StartElement{Name: nbioxml.Name{Local: "contact-ext:type"}}
	require.NoError(t, enc.EncodeToken(root))
	require.NoError(t, enc.EncodeToken(typ))
	require.NoError(t, enc.EncodeToken(nbioxml.CharData("registrant")))
	require.NoError(t, enc.EncodeToken(typ.End()))
	require.NoError(t, enc.EncodeToken(root.End()))
	require.NoError(t, enc.Flush())
	return buf.Bytes()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeCorpusFile(t *testing.T, name string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(corpusDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(corpusDir, name), data, 0o644))
}

func readCorpusFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(corpusDir, name))
	require.NoError(t, err, "corpus file %s missing; the corpus is frozen and never regenerated", name)
	return data
}

// indexEntry is one `TypeName<TAB>file` line of index.txt.
type indexEntry struct{ typ, file string }

func readIndex(t *testing.T) []indexEntry {
	t.Helper()
	var out []indexEntry
	for _, line := range strings.Split(strings.TrimSpace(string(readCorpusFile(t, "index.txt"))), "\n") {
		parts := strings.Split(line, "\t")
		require.Len(t, parts, 2, "malformed index line %q", line)
		out = append(out, indexEntry{parts[0], parts[1]})
	}
	return out
}

// exportedStructs parses the non-test sources of the package and returns the
// names of all exported struct types.
func exportedStructs(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, e.Name(), nil, 0)
		require.NoError(t, perr)
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				if _, isStruct := ts.Type.(*ast.StructType); isStruct && ts.Name.IsExported() {
					names = append(names, ts.Name.Name)
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

// checkIndex returns every completeness problem of the corpus: a struct with no
// marshal entry, an entry whose file is missing, and a file nothing references.
func checkIndex(structs []string, entries []indexEntry, files []string) []string {
	var problems []string
	marshalled := map[string]bool{}
	referenced := map[string]bool{"index.txt": true}
	present := map[string]bool{}
	for _, f := range files {
		present[f] = true
	}
	for _, e := range entries {
		referenced[e.file] = true
		if e.file == "marshal-"+e.typ+".xml" {
			marshalled[e.typ] = true
		}
		if !present[e.file] {
			problems = append(problems, fmt.Sprintf("indexed file %s is missing", e.file))
		}
	}
	for _, s := range structs {
		if !marshalled[s] {
			problems = append(problems, fmt.Sprintf("struct %s has no marshal corpus entry", s))
		}
	}
	for _, f := range files {
		if !referenced[f] {
			problems = append(problems, fmt.Sprintf("corpus file %s is not referenced by index.txt", f))
		}
	}
	return problems
}

func corpusFiles(t *testing.T) []string {
	t.Helper()
	des, err := os.ReadDir(corpusDir)
	require.NoError(t, err)
	var files []string
	for _, de := range des {
		files = append(files, de.Name())
	}
	sort.Strings(files)
	return files
}

func roundTrip(t *testing.T, c roundTripCase, input []byte) []byte {
	t.Helper()
	v := c.fresh()
	require.NoError(t, nbioxml.Unmarshal(input, v), "unmarshal %s", c.name)
	out, err := nbioxml.Marshal(v)
	require.NoError(t, err, "re-marshal %s", c.name)
	return out
}

// TestXMLCorpusV14_Generate writes the corpus. It only runs under
// -update-xml-compat and must be run once against a tree equal to v1.4.0.
func TestXMLCorpusV14_Generate(t *testing.T) {
	if !*updateXMLCompat {
		t.Skip("generator disabled; pass -update-xml-compat to create the v1.4.0 corpus")
	}
	var index []string
	values := corpusValues()
	for _, name := range sortedKeys(values) {
		out, err := nbioxml.Marshal(values[name])
		require.NoError(t, err, "marshal %s", name)
		writeCorpusFile(t, "marshal-"+name+".xml", out)
		index = append(index, name+"\tmarshal-"+name+".xml")
	}
	for _, c := range roundTripCases() {
		writeCorpusFile(t, "unmarshal-"+c.name+".xml", []byte(c.input))
		writeCorpusFile(t, "unmarshal-"+c.name+".out.xml", roundTrip(t, c, []byte(c.input)))
		index = append(index, c.name+"\tunmarshal-"+c.name+".xml", c.name+"\tunmarshal-"+c.name+".out.xml")
	}
	writeCorpusFile(t, "encoder-contact-ext-create.xml", encoderPathFrame(t))
	index = append(index, "(encoder)\tencoder-contact-ext-create.xml")
	sort.Strings(index)
	writeCorpusFile(t, "index.txt", []byte(strings.Join(index, "\n")+"\n"))
}

// TestXMLCorpusV14_Marshal checks that every exported struct marshals to its frozen golden.
func TestXMLCorpusV14_Marshal(t *testing.T) {
	values := corpusValues()
	for _, name := range sortedKeys(values) {
		t.Run(name, func(t *testing.T) {
			out, err := nbioxml.Marshal(values[name])
			require.NoError(t, err)
			assert.Equal(t, string(readCorpusFile(t, "marshal-"+name+".xml")), string(out))
		})
	}
	t.Run("encoder-path", func(t *testing.T) {
		assert.Equal(t, string(readCorpusFile(t, "encoder-contact-ext-create.xml")), string(encoderPathFrame(t)))
	})
}

// TestXMLCorpusV14_RoundTrip checks the response-direction types: unmarshal the
// frozen input, re-marshal, compare with the frozen output.
func TestXMLCorpusV14_RoundTrip(t *testing.T) {
	cases := roundTripCases()
	require.GreaterOrEqual(t, len(cases), 8)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			input := readCorpusFile(t, "unmarshal-"+c.name+".xml")
			assert.Equal(t, c.input, string(input), "frozen input drifted from the test table")
			assert.Equal(t, string(readCorpusFile(t, "unmarshal-"+c.name+".out.xml")), string(roundTrip(t, c, input)))
		})
	}
}

// TestXMLCorpusV14_Drift fails when an exported struct has no corpus entry, an
// indexed file is missing, or a corpus file is unreferenced.
func TestXMLCorpusV14_Drift(t *testing.T) {
	structs := exportedStructs(t)
	require.NotEmpty(t, structs)
	entries := readIndex(t)
	files := corpusFiles(t)

	assert.Empty(t, checkIndex(structs, entries, files), "corpus is incomplete")

	values := corpusValues()
	for _, s := range structs {
		assert.Contains(t, values, s, "corpusValues has no value for exported struct %s", s)
	}
	assert.Len(t, values, len(structs), "corpusValues has entries for types that no longer exist")

	t.Run("removed-index-line-is-detected", func(t *testing.T) {
		var trimmed []indexEntry
		for _, e := range entries {
			if e.file != "marshal-Poll.xml" {
				trimmed = append(trimmed, e)
			}
		}
		require.Len(t, trimmed, len(entries)-1)
		assert.NotEmpty(t, checkIndex(structs, trimmed, files), "dropping an index line must be reported")
	})
	t.Run("unreferenced-file-is-detected", func(t *testing.T) {
		assert.NotEmpty(t, checkIndex(structs, entries, append(append([]string{}, files...), "stray.xml")))
	})
	t.Run("missing-file-is-detected", func(t *testing.T) {
		assert.NotEmpty(t, checkIndex(structs, entries, files[1:]))
	})
}
