//go:build unit

package eppxsd

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

const exNS = "urn:example:unknown-1.0"

const exSchema = `<?xml version="1.0"?>
<schema xmlns="http://www.w3.org/2001/XMLSchema" xmlns:ex="` + exNS + `" targetNamespace="` + exNS + `" elementFormDefault="qualified">
 <element name="thing"><simpleType><restriction base="token"><maxLength value="5"/></restriction></simpleType></element>
</schema>`

func exFrame(val string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:check></check><extension><ex:thing xmlns:ex="` + exNS + `">` + val + `</ex:thing></extension><clTRID>t-1</clTRID></command></epp>`)
}

func TestExtraSchemaStrictlyValidated(t *testing.T) {
	base := mustBundle(t)
	r := base.Validate(exFrame("toolongvalue"), DirRequest)
	require.True(t, r.OK())
	require.Equal(t, []string{exNS}, r.Skipped)

	v, over, err := NewWithExtra(fstest.MapFS{"ex.xsd": {Data: []byte(exSchema)}})
	require.NoError(t, err)
	require.Empty(t, over)
	require.Contains(t, v.Namespaces(), exNS)
	r = v.Validate(exFrame("ok"), DirRequest)
	require.True(t, r.OK(), "%+v", r.Issues)
	require.Empty(t, r.Skipped)
	r = v.Validate(exFrame("toolongvalue"), DirRequest)
	require.False(t, r.OK())
}

func TestExtraOverridesBundledNamespace(t *testing.T) {
	const hostNS = "urn:ietf:params:xml:ns:host-1.0"
	strict := `<?xml version="1.0"?>
<schema xmlns="http://www.w3.org/2001/XMLSchema" xmlns:host="` + hostNS + `" targetNamespace="` + hostNS + `" elementFormDefault="qualified">
 <complexType name="addrType"><simpleContent><extension base="token"><attribute name="ip" type="token"/></extension></simpleContent></complexType>
 <element name="check"><complexType><sequence><element name="name" type="token" maxOccurs="unbounded"/></sequence></complexType></element>
</schema>`
	frame := []byte(`<?xml version="1.0"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check><host:check xmlns:host="` + hostNS + `"><host:name>a.example.com</host:name></host:check></check><clTRID>t-1</clTRID></command></epp>`)
	require.True(t, mustBundle(t).Validate(frame, DirRequest).OK())
	v, over, err := NewWithExtra(fstest.MapFS{"strict-host.xsd": {Data: []byte(strict)}})
	require.NoError(t, err)
	require.Equal(t, []string{hostNS}, over)
	bad := []byte(`<?xml version="1.0"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check><host:check xmlns:host="` + hostNS + `"><host:bogus>x</host:bogus></host:check></check><clTRID>t-1</clTRID></command></epp>`)
	require.False(t, v.Validate(bad, DirRequest).OK())
}

func TestExtraBrokenSchemaNamesFile(t *testing.T) {
	_, _, err := NewWithExtra(fstest.MapFS{
		"good.xsd":   {Data: []byte(exSchema)},
		"broken.xsd": {Data: []byte(`<schema xmlns="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:x"><element name="a" type="nope:zzz"/>`)},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "broken.xsd")
}

func TestExtraIgnoresNonXSD(t *testing.T) {
	v, over, err := NewWithExtra(fstest.MapFS{
		"README.txt":    {Data: []byte("not a schema")},
		"sub/inner.xsd": {Data: []byte("garbage")},
		"notes.xsd.bak": {Data: []byte("garbage")},
	})
	require.NoError(t, err)
	require.Empty(t, over)
	require.Equal(t, mustBundle(t).Namespaces(), v.Namespaces())
}
