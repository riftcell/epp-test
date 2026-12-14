//go:build unit

package profile

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func euridFrame(inner string) []byte {
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create/><extension>` + inner + `</extension></command></epp>`)
}

func euridType(typ string) []byte {
	return euridFrame(`<contact-ext:create xmlns:contact-ext="urn:ietf:params:xml:ns:contact-ext-1.3"><contact-ext:type>` + typ + `</contact-ext:type></contact-ext:create>`)
}

func TestEuridContactType(t *testing.T) {
	p, err := Get("eurid")
	require.NoError(t, err)
	lines := capture(p)

	missing := &result.Spec{Code: result.CodeParamMissing, Value: "contact-ext:type", Reason: "[eurid.contact.type] contact-ext type is required"}
	assert.Equal(t, missing, p.PreContactCreate(Env{}, euridFrame(""), &store.ContactCreate{}))
	assert.Equal(t, missing, p.PreContactCreate(Env{}, euridFrame(`<contact-ext:create xmlns:contact-ext="urn:ietf:params:xml:ns:contact-ext-1.3"/>`), &store.ContactCreate{}))

	for _, ty := range []string{"registrant", "billing", "tech", "onsite"} {
		assert.Nil(t, p.PreContactCreate(Env{}, euridType(ty), &store.ContactCreate{}), ty)
	}
	assert.Equal(t, &result.Spec{Code: result.CodePolicyError, Value: "admin",
		Reason: "[eurid.contact.type] contact-ext type must be registrant, billing, tech or onsite"},
		p.PreContactCreate(Env{}, euridType("admin"), &store.ContactCreate{}))

	assert.Len(t, *lines, 1, "guess rule logged once")
	assert.Contains(t, (*lines)[0], "guess rule eurid.contact.type")
}

func TestEuridContactUpdateNoOp(t *testing.T) {
	p, err := Get("eurid")
	require.NoError(t, err)
	assert.Nil(t, p.PreContactUpdate(Env{}, euridType("admin"), &store.ContactUpdate{}))
}
