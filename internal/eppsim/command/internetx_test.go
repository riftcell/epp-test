//go:build unit

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func inxFrame(inner string) []byte {
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check/><extension>` + inner + `</extension></command></epp>`)
}

func TestDecodeFeeCheck(t *testing.T) {
	var f FeeCheck
	require.NoError(t, DecodeExtension(inxFrame(`<fee:check xmlns:fee="`+NSFee+`"><fee:currency> EUR </fee:currency>`+
		`<fee:command name="renew"><fee:period unit="y"> 3 </fee:period></fee:command><fee:command name="create"/></fee:check>`), "check", NSFee, &f))
	assert.Equal(t, "EUR", f.Currency)
	require.Len(t, f.Commands, 2)
	assert.Equal(t, "renew", f.Commands[0].Name)
	require.NotNil(t, f.Commands[0].Period)
	assert.Equal(t, "y", f.Commands[0].Period.Unit)
	assert.Equal(t, "3", f.Commands[0].Period.Value)
	assert.Nil(t, f.Commands[1].Period)
}

func TestDecodeFeeCheckAbsent(t *testing.T) {
	var f FeeCheck
	assert.ErrorIs(t, DecodeExtension(inxFrame(``), "check", NSFee, &f), ErrNoPayload)
}

func TestDecodeDomainrobotStrict(t *testing.T) {
	var c DomainrobotContact
	require.NoError(t, DecodeExtension(inxFrame(`<domainrobot:contact xmlns:domainrobot="`+NSDomainrobot+`"><domainrobot:strict> true </domainrobot:strict><domainrobot:other>x</domainrobot:other></domainrobot:contact>`), "contact", NSDomainrobot, &c))
	require.NotNil(t, c.Strict)
	assert.Equal(t, "true", *c.Strict)
	var empty DomainrobotContact
	require.NoError(t, DecodeExtension(inxFrame(`<domainrobot:contact xmlns:domainrobot="`+NSDomainrobot+`"/>`), "contact", NSDomainrobot, &empty))
	assert.Nil(t, empty.Strict)
}
