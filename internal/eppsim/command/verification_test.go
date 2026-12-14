//go:build unit

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const verNS = `xmlns:verification="` + NSNicatVerification + `"`

func TestDecodeVerificationCreate(t *testing.T) {
	ext := `<verification:create ` + verNS + `><verification:report receivedDate=" x " clID="y"><verification:result> success </verification:result><verification:verificationDate> 2026-01-01T00:00:00Z </verification:verificationDate><verification:method> ID-Check </verification:method><verification:agent>a</verification:agent></verification:report></verification:create>`
	var v VerificationCreateUpdate
	require.NoError(t, DecodeExtension(extFrameFor(domCreate, ext), "create", NSNicatVerification, &v))
	require.Len(t, v.Reports, 1)
	r := v.Reports[0]
	assert.Equal(t, "success", r.Result)
	assert.Equal(t, "x", r.ReceivedDate)
	assert.Equal(t, "y", r.ClID)
	require.NotNil(t, r.VerificationDate)
	assert.Equal(t, "2026-01-01T00:00:00Z", *r.VerificationDate)
	assert.Equal(t, "ID-Check", *r.Method)
	assert.Nil(t, r.Reference)
	assert.Equal(t, "a", *r.Agent)
}

func TestDecodeVerificationWrongNamespace(t *testing.T) {
	ext := `<verification:create xmlns:verification="urn:ietf:params:xml:ns:at-ext-verification-1.0"><verification:report><verification:result>success</verification:result></verification:report></verification:create>`
	var v VerificationCreateUpdate
	err := DecodeExtension(extFrameFor(domCreate, ext), "create", NSNicatVerification, &v)
	require.ErrorIs(t, err, ErrNoPayload)
}
