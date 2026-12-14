//go:build unit

package command

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func extFrameFor(cmd, ext string) []byte {
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>` + cmd + `<extension>` + ext + `</extension><clTRID>T</clTRID></command></epp>`)
}

const domCreate = `<create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name></domain:create></create>`

const dsXML = `<secDNS:dsData><secDNS:keyTag> 12345 </secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest> 49FD </secDNS:digest></secDNS:dsData>`

func TestDecodeExtensionSecDNSCreate(t *testing.T) {
	ext := `<secDNS:create xmlns:secDNS="` + NSSecDNS + `"><secDNS:maxSigLife>604800</secDNS:maxSigLife>` + dsXML + dsXML + `</secDNS:create>`
	var c SecDNSCreate
	require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "create", NSSecDNS, &c))
	require.NotNil(t, c.MaxSigLife)
	assert.Equal(t, "604800", *c.MaxSigLife)
	require.Len(t, c.DSData, 2)
	assert.Equal(t, "12345", c.DSData[0].KeyTag)
	assert.Equal(t, "3", c.DSData[0].Alg)
	assert.Equal(t, "1", c.DSData[0].DigestType)
	assert.Equal(t, "49FD", c.DSData[0].Digest)
	assert.False(t, c.HasKeyData())
}

func TestDecodeExtensionAbsent(t *testing.T) {
	frame := []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>` + domCreate + `<clTRID>T</clTRID></command></epp>`)
	var c SecDNSCreate
	err := DecodeExtension(frame, "create", NSSecDNS, &c)
	assert.True(t, errors.Is(err, ErrNoPayload))
}

func TestDecodeExtensionOtherNamespace(t *testing.T) {
	ext := `<secDNS:create xmlns:secDNS="` + NSSecDNS10 + `">` + dsXML + `</secDNS:create>`
	var c SecDNSCreate
	err := DecodeExtension(extFrameFor(domCreate, ext), "create", NSSecDNS, &c)
	assert.True(t, errors.Is(err, ErrNoPayload))
}

func TestDecodeExtensionSecDNSUpdate(t *testing.T) {
	ext := `<secDNS:update xmlns:secDNS="` + NSSecDNS + `" urgent=" false "><secDNS:rem><secDNS:all>true</secDNS:all></secDNS:rem><secDNS:add>` + dsXML + `</secDNS:add><secDNS:chg><secDNS:maxSigLife>86400</secDNS:maxSigLife></secDNS:chg></secDNS:update>`
	var u SecDNSUpdate
	require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "update", NSSecDNS, &u))
	assert.Equal(t, "false", u.Urgent)
	require.NotNil(t, u.Rem)
	require.NotNil(t, u.Rem.All)
	assert.Equal(t, "true", *u.Rem.All)
	require.NotNil(t, u.Add)
	require.Len(t, u.Add.DSData, 1)
	require.NotNil(t, u.Chg)
	assert.Equal(t, "86400", *u.Chg.MaxSigLife)
	assert.False(t, u.HasKeyData())

	var e SecDNSUpdate
	ext = `<secDNS:update xmlns:secDNS="` + NSSecDNS + `"><secDNS:add>` + dsXML + `</secDNS:add></secDNS:update>`
	require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "update", NSSecDNS, &e))
	assert.Nil(t, e.Rem)
	assert.Nil(t, e.Chg)
	assert.NotNil(t, e.Add)
}

func TestSecDNSKeyData(t *testing.T) {
	kd := `<secDNS:keyData><secDNS:flags>257</secDNS:flags></secDNS:keyData>`
	embedded := `<secDNS:dsData><secDNS:keyTag>1</secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>AA</secDNS:digest>` + kd + `</secDNS:dsData>`
	open := `xmlns:secDNS="` + NSSecDNS + `"`
	for name, body := range map[string]string{"top": kd, "embedded": embedded} {
		var c SecDNSCreate
		ext := `<secDNS:create ` + open + `>` + body + `</secDNS:create>`
		require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "create", NSSecDNS, &c), name)
		assert.True(t, c.HasKeyData(), "create "+name)

		var u SecDNSUpdate
		ext = `<secDNS:update ` + open + `><secDNS:add>` + body + `</secDNS:add></secDNS:update>`
		require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "update", NSSecDNS, &u), name)
		assert.True(t, u.HasKeyData(), "add "+name)

		var r SecDNSUpdate
		ext = `<secDNS:update ` + open + `><secDNS:rem>` + body + `</secDNS:rem></secDNS:update>`
		require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "update", NSSecDNS, &r), name)
		assert.True(t, r.HasKeyData(), "rem "+name)
	}
}

const rgpUpd = `<domain:update xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name></domain:update>`

func TestDecodeExtensionRGP(t *testing.T) {
	req := `<rgp:update xmlns:rgp="` + NSRGP + `"><rgp:restore op="request"/></rgp:update>`
	var u RGPUpdate
	require.NoError(t, DecodeExtension(extFrameFor(`<update>`+rgpUpd+`</update>`, req), "update", NSRGP, &u))
	require.NotNil(t, u.Restore)
	assert.Equal(t, "request", u.Restore.Op)
	assert.Nil(t, u.Restore.Report)

	rep := `<rgp:update xmlns:rgp="` + NSRGP + `"><rgp:restore op="report"><rgp:report>` +
		`<rgp:preData> <a>pre</a> </rgp:preData><rgp:postData>post</rgp:postData>` +
		`<rgp:delTime>2026-01-01T00:00:00Z</rgp:delTime><rgp:resTime>2026-01-02T00:00:00Z</rgp:resTime>` +
		`<rgp:resReason>why</rgp:resReason><rgp:statement>one</rgp:statement><rgp:statement>two</rgp:statement>` +
		`<rgp:other>misc</rgp:other></rgp:report></rgp:restore></rgp:update>`
	var r RGPUpdate
	require.NoError(t, DecodeExtension(extFrameFor(`<update>`+rgpUpd+`</update>`, rep), "update", NSRGP, &r))
	require.NotNil(t, r.Restore)
	assert.Equal(t, "report", r.Restore.Op)
	rp := r.Restore.Report
	require.NotNil(t, rp)
	require.NotNil(t, rp.PreData)
	assert.Equal(t, "<a>pre</a>", rp.PreData.Inner)
	assert.NotNil(t, rp.PostData)
	assert.Equal(t, "2026-01-01T00:00:00Z", *rp.DelTime)
	assert.Equal(t, "2026-01-02T00:00:00Z", *rp.ResTime)
	assert.Equal(t, "why", *rp.ResReason)
	require.Len(t, rp.Statement, 2)
	assert.Equal(t, "two", rp.Statement[1].Text)
	assert.NotNil(t, rp.Other)
}

func TestDecodeExtensionDepth(t *testing.T) {
	deep := strings.Repeat("<x>", MaxDepth+2) + strings.Repeat("</x>", MaxDepth+2)
	ext := `<o:foo xmlns:o="urn:other">` + deep + `</o:foo><secDNS:create xmlns:secDNS="` + NSSecDNS + `"></secDNS:create>`
	var c SecDNSCreate
	err := DecodeExtension(extFrameFor(domCreate, ext), "create", NSSecDNS, &c)
	assert.Error(t, err)
}
