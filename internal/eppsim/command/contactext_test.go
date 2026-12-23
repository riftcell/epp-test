//go:build unit

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeEuridContactExt(t *testing.T) {
	frame := []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create/><extension>` +
		`<contact-ext:create xmlns:contact-ext="urn:ietf:params:xml:ns:contact-ext-1.3"><contact-ext:type> tech </contact-ext:type></contact-ext:create>` +
		`</extension></command></epp>`)
	var c EuridContactExtCreate
	require.NoError(t, DecodeExtension(frame, "create", NSEuridContactExt, &c))
	require.NotNil(t, c.Type)
	assert.Equal(t, "tech", *c.Type)

	var d EuridContactExtCreate
	assert.ErrorIs(t, DecodeExtension([]byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create/></command></epp>`), "create", NSEuridContactExt, &d), ErrNoPayload)
}

func TestDecodeExtensionAny(t *testing.T) {
	frame := []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create/><extension><c:create xmlns:c="http://www.eurid.eu/xml/epp/contact-ext-1.4"><c:type>tech</c:type></c:create></extension></command></epp>`)
	var c EuridContactExtCreate
	assert.ErrorIs(t, DecodeExtension(frame, "create", NSEuridContactExt, &c), ErrNoPayload)
	require.NoError(t, DecodeExtensionAny(frame, "create", []string{NSEuridContactExt, "http://www.eurid.eu/xml/epp/contact-ext-1.4"}, &c))
	require.NotNil(t, c.Type)
	assert.Equal(t, "tech", *c.Type)
}
