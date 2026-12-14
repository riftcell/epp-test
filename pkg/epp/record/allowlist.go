package record

import (
	"sort"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

// class says how one element's text or one attribute's value is treated.
type class int

const (
	clKeep      class = iota // structural or non-sensitive: unchanged
	clDate                   // timestamps: unchanged (shifting happens at replay compile)
	clPW                     // secrets (pw, newPW, authInfo): REDACTED-N
	clCID                    // contact ids: c-N
	clCLID                   // registrar ids (clID, crID, ...): r-N
	clName                   // domain name: pseudonymised at --redact=names
	clHostName               // host name: pseudonymised at --redact=names
	clIP                     // host address: documentation range at --redact=names
	clPIIName                // contact person name
	clPIIOrg                 // contact organisation
	clPIIStreet              // contact street
	clPIICity                // contact city
	clPIISP                  // contact state/province
	clPIIPC                  // contact postal code
	clPIIVoice               // contact voice
	clPIIFax                 // contact fax
	clPIIEmail               // contact email
	clPIIExt                 // voice/fax extension attribute
	clRed                    // always REDACTED
	clScrub                  // free text: known originals replaced by their pseudonyms
	clMoney                  // balances: 0.00
)

// nsRules is the redaction policy of one namespace. Element keys are local names;
// attribute keys are "<elem>@<attr>" or "*@<attr>".
type nsRules struct {
	uri        string
	unmodelled bool
	elems      map[string]class
	attrs      map[string]class
}

type group struct {
	c     class
	names string
}

func g(c class, names string) group { return group{c, names} }

func table(groups ...group) map[string]class {
	m := map[string]class{}
	for _, gr := range groups {
		start := -1
		for i := 0; i <= len(gr.names); i++ {
			if i == len(gr.names) || gr.names[i] == ' ' {
				if start >= 0 {
					m[gr.names[start:i]] = gr.c
					start = -1
				}
			} else if start < 0 {
				start = i
			}
		}
	}
	return m
}

// Fee table note (RESEARCH open question 3): third_party/internetx/rfc8748_fee_extension.xsd
// defines no dateTime-typed element; the decimals are fee, credit, balance and creditLimit.
// So fee-1.0 has no DATE elements (validUntil/validFrom are not part of this schema).
// TestAllKnownNamespacesClassified locks this against the XSD.
//
// Assumption A-06 (RESEARCH open question 3): third-party extension elements the mock does
// not model (EURid contact-ext beyond type, InternetX domainrobot beyond strict, the four
// advertised-only EURid namespaces) are fail-closed REDACTED. Extending is a data-only change here.

var (
	eppNS = "urn:ietf:params:xml:ns:epp-1.0"

	secdnsElems = table(g(clKeep, "maxSigLife keyTag alg digestType digest flags protocol pubKey"))
	secdnsAttrs = table(g(clKeep, "*@urgent"))

	verifElems = table(g(clKeep, "result method"), g(clDate, "verificationDate"), g(clRed, "reference"), g(clPIIName, "agent"))
	verifAttrs = table(g(clDate, "report@receivedDate"), g(clCLID, "report@clID"), g(clKeep, "*@s"))
)

var allowList = []nsRules{
	{
		uri: eppNS,
		elems: table(
			g(clKeep, "clTRID svTRID version lang objURI extURI svID svDate"),
			g(clScrub, "msg reason value"),
			g(clDate, "qDate"),
			g(clCLID, "clID"),
			g(clPW, "pw newPW"),
			g(clRed, "unspec"),
		),
		attrs: table(g(clKeep, "*@code *@lang *@op *@msgID *@count msgQ@id")),
	},
	{
		uri: command.NSDomain,
		elems: table(
			g(clName, "name"),
			g(clHostName, "hostObj hostName host"),
			g(clIP, "hostAddr"),
			g(clCID, "registrant contact"),
			g(clCLID, "clID crID upID reID acID"),
			g(clDate, "crDate upDate exDate trDate reDate acDate paDate"),
			g(clPW, "pw"),
			g(clRed, "ext"),
			g(clKeep, "roid period curExpDate trStatus clTRID svTRID"),
			g(clScrub, "status reason"),
		),
		attrs: table(g(clKeep, "*@avail *@s *@lang *@unit *@type *@ip *@hosts *@paResult *@roid")),
	},
	{
		uri: command.NSContact,
		elems: table(
			g(clCID, "id"),
			g(clPIIName, "name"), g(clPIIOrg, "org"), g(clPIIStreet, "street"), g(clPIICity, "city"),
			g(clPIISP, "sp"), g(clPIIPC, "pc"), g(clKeep, "cc"),
			g(clPIIVoice, "voice"), g(clPIIFax, "fax"), g(clPIIEmail, "email"),
			g(clCLID, "clID crID upID reID acID"),
			g(clDate, "crDate upDate trDate reDate acDate paDate"),
			g(clPW, "pw"),
			g(clRed, "ext"),
			g(clKeep, "roid trStatus clTRID svTRID"),
			g(clScrub, "status reason"),
		),
		attrs: table(
			g(clKeep, "*@type *@avail *@s *@lang *@flag *@paResult *@roid"),
			g(clPIIExt, "voice@x fax@x"),
		),
	},
	{
		uri: command.NSHost,
		elems: table(
			g(clHostName, "name"), g(clIP, "addr"),
			g(clCLID, "clID crID upID reID acID"),
			g(clDate, "crDate upDate trDate"),
			g(clKeep, "roid clTRID svTRID"),
			g(clScrub, "status reason"),
		),
		attrs: table(g(clKeep, "*@ip *@avail *@s *@lang *@roid")),
	},
	{uri: command.NSSecDNS, elems: secdnsElems, attrs: secdnsAttrs},
	{uri: command.NSSecDNS10, elems: secdnsElems, attrs: secdnsAttrs},
	{
		uri: command.NSRGP,
		elems: table(
			g(clScrub, "rgpStatus"),
			g(clRed, "preData postData resReason statement other"),
			g(clDate, "delTime resTime"),
		),
		attrs: table(g(clKeep, "*@s *@lang *@op")),
	},
	{
		uri: command.NSFee,
		elems: table(
			g(clKeep, "currency period class fee credit command"),
			g(clScrub, "reason"),
			g(clName, "objID"),
			g(clMoney, "balance creditLimit"),
		),
		attrs: table(g(clKeep, "*@name *@phase *@subphase *@unit *@avail *@description *@refundable *@grace-period *@applied *@lang")),
	},
	{uri: command.NSNicatVerification, elems: verifElems, attrs: verifAttrs},
	{uri: "urn:ietf:params:xml:ns:at-ext-verification-1.0", elems: verifElems, attrs: verifAttrs},
	{uri: command.NSEuridContactExt, elems: table(g(clKeep, "type"))},
	{uri: command.NSDomainrobot, elems: table(g(clKeep, "strict"))},
	{uri: "urn:ietf:params:xml:ns:domain-ext-2.4", unmodelled: true},
	{uri: "urn:ietf:params:xml:ns:nsgroup-1.1", unmodelled: true},
	{uri: "urn:ietf:params:xml:ns:homoglyph-1.0", unmodelled: true},
	{uri: "urn:ietf:params:xml:ns:dnsQuality-2.0", unmodelled: true},
}

var rulesByURI = func() map[string]*nsRules {
	m := make(map[string]*nsRules, len(allowList))
	for i := range allowList {
		m[allowList[i].uri] = &allowList[i]
	}
	return m
}()

// KnownNamespaces returns every namespace in the allow-list, unmodelled ones included, sorted.
func KnownNamespaces() []string {
	out := make([]string, 0, len(allowList))
	for _, r := range allowList {
		out = append(out, r.uri)
	}
	sort.Strings(out)
	return out
}

func (r *nsRules) elemClass(local string) (class, bool) {
	c, ok := r.elems[local]
	return c, ok
}

func (r *nsRules) attrClass(elem, local string) (class, bool) {
	if c, ok := r.attrs[elem+"@"+local]; ok {
		return c, true
	}
	c, ok := r.attrs["*@"+local]
	return c, ok
}
