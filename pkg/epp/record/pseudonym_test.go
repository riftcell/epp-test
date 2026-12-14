//go:build unit

package record

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPseudonymStable(t *testing.T) {
	p := newPseudonyms()
	assert.Equal(t, "REDACTED-1", p.pw("a"))
	assert.Equal(t, "REDACTED-2", p.pw("b"))
	assert.Equal(t, "REDACTED-1", p.pw("a"))
	assert.Equal(t, "c-1", p.cid("x"))
	assert.Equal(t, "c-2", p.cid("y"))
	assert.Equal(t, "r-1", p.clid("reg"))
	assert.Equal(t, "Person 1", p.piiOf(clPIIName, "Jane"))
	assert.Equal(t, "Person 1", p.piiOf(clPIIName, "Jane"))
	assert.Equal(t, "+1.5550000001", p.piiOf(clPIIVoice, "+49.1"))
	assert.Equal(t, "user1@example.invalid", p.piiOf(clPIIEmail, "j@x.test"))
	assert.Equal(t, "ST", p.piiOf(clPIISP, "Bayern"))
	assert.Equal(t, "00000", p.piiOf(clPIIPC, "80331"))
}

func TestPseudonymCollisionBump(t *testing.T) {
	q := newPseudonyms()
	assert.Equal(t, "c-1", q.cid("c-1")) // self-map
	assert.Equal(t, "c-2", q.cid("other"))
	r := newPseudonyms()
	assert.Equal(t, "c-1", r.cid("first"))
	assert.Equal(t, "c-2", r.cid("c-1")) // c-1 already issued to a different original
}

func TestPseudonymNames(t *testing.T) {
	p := newPseudonyms()
	assert.Equal(t, "d1.example.com", p.domain("shop.example-corp.com"))
	assert.Equal(t, "ns1.d1.example.com", p.host("ns1.example-corp.com"))
	assert.Equal(t, "h1.d1.example.com", p.host("mail.example-corp.com"))
	assert.Equal(t, "d2.example.uk", p.domain("foo.co.uk")) // Decision UD-03
	assert.Equal(t, "d2.example.uk", p.domain("bar.co.uk"))
	assert.Equal(t, "192.0.2.1", p.ip("198.51.100.77"))
	assert.Equal(t, "2001:db8::2", p.ip("2001:abc::1"))
	assert.Equal(t, "REDACTED", p.ip("junk"))
	assert.Equal(t, "co.uk", registrableKey("Foo.Bar.co.uk."))
}

func TestPseudonymScrub(t *testing.T) {
	p := newPseudonyms()
	p.cid("CID-9")
	p.clid("CID-9-long")
	assert.Equal(t, "no c-1 here, r-1.", p.scrub("no CID-9 here, CID-9-long."))
	assert.Equal(t, "unrelated XCID-9X", p.scrub("unrelated XCID-9X"))
}
