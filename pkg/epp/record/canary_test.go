//go:build unit

package record

// Canary values are fake, test-only and must never resemble real credentials.

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	okResp = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>Command completed successfully</msg></result><trID><clTRID>t1</clTRID><svTRID>s1</svTRID></trID></response></epp>`

	canaryLoginReq = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login><clID>CANARY-CLID-1</clID><pw>CANARY-PW-7f3a</pw><newPW>CANARY-NEWPW-2b8e</newPW><options><version>1.0</version><lang>en</lang></options><svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login><clTRID>l1</clTRID></command></epp>`

	canaryContactCreate = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><contact:create xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>CANARY-CID-1</contact:id><contact:postalInfo type="int"><contact:name>Canary Person</contact:name><contact:org>Canary Muster GmbH</contact:org><contact:addr><contact:street>Canarystrasse 12</contact:street><contact:city>Canaryville</contact:city><contact:sp>BY</contact:sp><contact:pc>80331</contact:pc><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo><contact:voice x="9">+49.1234567890</contact:voice><contact:email>canary.person@leak.test</contact:email><contact:authInfo><contact:pw>CANARY-AUTH-91c2</contact:pw></contact:authInfo></contact:create></create><clTRID>c1</clTRID></command></epp>`

	canaryContactInfoReq  = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><info><contact:info xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>CANARY-CID-1</contact:id></contact:info></info><clTRID>c2</clTRID></command></epp>`
	canaryContactInfoResp = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>Info for CANARY-CID-1 owned by CANARY-CLID-1</msg></result><resData><contact:infData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>CANARY-CID-1</contact:id><contact:roid>C1-TEST</contact:roid><contact:postalInfo type="int"><contact:name>Canary Person</contact:name><contact:org>Canary Muster GmbH</contact:org><contact:addr><contact:street>Canarystrasse 12</contact:street><contact:city>Canaryville</contact:city><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo><contact:voice>+49.1234567890</contact:voice><contact:email>canary.person@leak.test</contact:email><contact:clID>CANARY-CLID-1</contact:clID><contact:crID>CANARY-CLID-1</contact:crID><contact:crDate>2026-01-01T00:00:00Z</contact:crDate><contact:authInfo><contact:pw>CANARY-AUTH-91c2</contact:pw></contact:authInfo></contact:infData></resData><trID><clTRID>c2</clTRID><svTRID>s2</svTRID></trID></response></epp>`

	canaryContactUpdate = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><update><contact:update xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>CANARY-CID-1</contact:id><contact:chg><contact:postalInfo type="loc"><contact:name>Canary Person</contact:name></contact:postalInfo><contact:email>canary.person@leak.test</contact:email><contact:authInfo><contact:pw>CANARY-AUTH-91c2</contact:pw></contact:authInfo></contact:chg></contact:update></update><clTRID>c3</clTRID></command></epp>`

	canaryDomainCreate = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>canary-domain.test</domain:name><domain:period unit="y">1</domain:period><domain:ns><domain:hostObj>ns1.canary-domain.test</domain:hostObj></domain:ns><domain:registrant>CANARY-CID-1</domain:registrant><domain:contact type="admin">CANARY-CID-1</domain:contact><domain:authInfo><domain:pw>CANARY-AUTH-91c2</domain:pw></domain:authInfo></domain:create></create><extension><x:thing xmlns:x="urn:example:canary-1.0" k="CANARY-EXT-77"><x:v>CANARY-EXT-77</x:v></x:thing></extension><clTRID>d1</clTRID></command></epp>`
	canaryDomainResp   = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>canary-domain.test created for CANARY-CLID-1</msg></result><resData><domain:creData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>canary-domain.test</domain:name><domain:crDate>2026-01-01T00:00:00Z</domain:crDate></domain:creData></resData><trID><clTRID>d1</clTRID><svTRID>s3</svTRID></trID></response></epp>`

	canaryTransfer = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><transfer op="request"><domain:transfer xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>canary-domain.test</domain:name><domain:authInfo><domain:pw>CANARY-AUTH-91c2</domain:pw></domain:authInfo></domain:transfer></transfer><clTRID>t3</clTRID></command></epp>`

	canaryHost = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><host:create xmlns:host="urn:ietf:params:xml:ns:host-1.0"><host:name>ns1.canary-domain.test</host:name><host:addr ip="v4">198.51.100.77</host:addr></host:create></create><clTRID>h1</clTRID></command></epp>`

	canaryPollReq  = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="req"/><clTRID>p1</clTRID></command></epp>`
	canaryPollResp = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1301"><msg>ack to dequeue</msg></result><msgQ count="1" id="5"><qDate>2026-01-01T00:00:00Z</qDate><msg>Transfer of canary-domain.test by CANARY-CLID-1</msg></msgQ><resData><domain:trnData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>canary-domain.test</domain:name><domain:reID>CANARY-CLID-1</domain:reID><domain:acID>CANARY-CLID-1</domain:acID></domain:trnData></resData><trID><clTRID>p1</clTRID><svTRID>s4</svTRID></trID></response></epp>`
	canaryPollAck  = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="ack" msgID="5"/><clTRID>p2</clTRID></command></epp>`

	canaryRGP = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><update><domain:update xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>canary-domain.test</domain:name></domain:update></update><extension><rgp:update xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><rgp:restore op="report"><rgp:report><rgp:preData>CANARY-EXT-77 pre</rgp:preData><rgp:postData>CANARY-EXT-77 post</rgp:postData><rgp:delTime>2026-01-01T00:00:00Z</rgp:delTime><rgp:resTime>2026-01-02T00:00:00Z</rgp:resTime><rgp:resReason>CANARY-EXT-77 reason</rgp:resReason><rgp:statement>CANARY-EXT-77</rgp:statement></rgp:report></rgp:restore></rgp:update></extension><clTRID>r1</clTRID></command></epp>`

	canaryNicat = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><contact:create xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>CANARY-CID-1</contact:id></contact:create></create><extension><v:verification xmlns:v="http://www.nic.at/xsd/at-ext-verification-1.0"><v:report receivedDate="2026-01-01" clID="CANARY-CLID-1"><v:reference>CANARY-REF-5d1</v:reference><v:agent>Canary Person</v:agent><v:method>sms</v:method></v:report></v:verification></extension><clTRID>n1</clTRID></command></epp>`
)

type pair struct{ req, resp string }

func canarySession() []pair {
	return []pair{
		{canaryLoginReq, okResp},
		{canaryContactCreate, okResp},
		{canaryContactInfoReq, canaryContactInfoResp},
		{canaryContactUpdate, okResp},
		{canaryDomainCreate, canaryDomainResp},
		{canaryTransfer, okResp},
		{canaryHost, okResp},
		{canaryPollReq, canaryPollResp},
		{canaryPollAck, okResp},
		{canaryRGP, okResp},
		{canaryNicat, okResp},
	}
}

func recordCanary(t *testing.T, level Level) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := newTestWriter(t, &buf, level)
	for _, p := range canarySession() {
		require.NoError(t, w.Record([]byte(p.req), []byte(p.resp)))
	}
	require.NoError(t, w.Finish())
	return buf.Bytes()
}

var canaryStrict = []string{
	"CANARY-PW-7f3a", "CANARY-NEWPW-2b8e", "CANARY-AUTH-91c2", "canary.person@leak.test", "+49.1234567890",
	"Canary Muster GmbH", "Canarystrasse 12", "Canaryville", "CANARY-CID-1", "CANARY-CLID-1", "CANARY-REF-5d1", "CANARY-EXT-77",
}

func TestCanaryStrict(t *testing.T) {
	out := recordCanary(t, LevelStrict)
	for _, c := range canaryStrict {
		assert.False(t, bytes.Contains(out, []byte(c)), "leaked %q", c)
	}
	assert.Contains(t, string(out), "canary-domain.test", "strict keeps names")
	assert.Contains(t, string(out), "c-1")
}

func TestCanaryNames(t *testing.T) {
	out := recordCanary(t, LevelNames)
	for _, c := range append(canaryStrict, "canary-domain.test", "ns1.canary-domain.test", "198.51.100.77") {
		assert.False(t, bytes.Contains(out, []byte(c)), "leaked %q", c)
	}
}

func TestCanaryLoginNeverStored(t *testing.T) {
	for _, l := range []Level{LevelStrict, LevelNames, LevelNone} {
		out := recordCanary(t, l)
		assert.False(t, bytes.Contains(out, []byte("CANARY-PW-7f3a")), string(l))
		assert.False(t, bytes.Contains(out, []byte("CANARY-NEWPW-2b8e")), string(l))
		assert.NotContains(t, string(out), "<login>", string(l))
	}
}

func TestCanaryRoundTrip(t *testing.T) {
	out := recordCanary(t, LevelStrict)
	rec, err := Parse("canary", out)
	require.NoError(t, err)
	require.NotEmpty(t, rec.Exchanges)
	for _, ex := range rec.Exchanges {
		for _, doc := range []string{ex.Request, ex.Response} {
			dec := xml.NewDecoder(strings.NewReader(doc))
			for {
				_, err := dec.Token()
				if err != nil {
					assert.Equal(t, "EOF", err.Error(), ex.Command)
					break
				}
			}
		}
	}
}

func FuzzRedact(f *testing.F) {
	for _, p := range canarySession() {
		f.Add([]byte(p.req))
		f.Add([]byte(p.resp))
	}
	f.Fuzz(func(t *testing.T, doc []byte) {
		out, err := NewRedactor(LevelStrict, func(string) {}).Redact(doc)
		if err != nil {
			return
		}
		dec := xml.NewDecoder(bytes.NewReader(out))
		for {
			tok, err := dec.Token()
			if err != nil {
				assert.Equal(t, "EOF", err.Error(), "output not well-formed")
				return
			}
			// Any pw element text must not carry the canary through.
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "pw" {
				var s string
				if err := dec.DecodeElement(&s, &se); err == nil {
					assert.NotContains(t, s, "CANARY")
				}
			}
		}
	})
}
