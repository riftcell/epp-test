//go:build unit

package registrar_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func ds() registrar.DSData {
	return registrar.DSData{KeyTag: 12345, Alg: 13, DigestType: 1, Digest: "49FD46E6C4B45C55D4AC"}
}

func is2005(t *testing.T, err error) {
	t.Helper()
	var e *registrar.EPPError
	if assert.True(t, errors.As(err, &e), "want EPPError, got %v", err) {
		assert.Equal(t, 2005, e.Code)
	}
}

func TestDSDataValidate(t *testing.T) {
	assert.NoError(t, registrar.SecDNSCreate{DS: []registrar.DSData{ds()}}.Validate())
	bad := []registrar.DSData{
		{12345, 13, 1, ""}, {12345, 13, 1, "zz"}, {12345, 13, 1, "ABC"},
		{-1, 13, 1, "AB"}, {65536, 13, 1, "AB"}, {1, 256, 1, "AB"}, {1, 13, -1, "AB"}, {1, 13, 256, "AB"},
	}
	for _, d := range bad {
		is2005(t, registrar.SecDNSCreate{DS: []registrar.DSData{d}}.Validate())
	}
	// digest length vs digestType is not checked
	assert.NoError(t, registrar.SecDNSCreate{DS: []registrar.DSData{{1, 13, 2, "AB"}}}.Validate())
}

func TestSecDNSCreateValidateEmpty(t *testing.T) {
	is2005(t, registrar.SecDNSCreate{}.Validate())
}

func TestSecDNSUpdateValidate(t *testing.T) {
	assert.NoError(t, registrar.SecDNSUpdate{Name: "a.de", Add: []registrar.DSData{ds()}}.Validate())
	assert.NoError(t, registrar.SecDNSUpdate{Name: "a.de", RemAll: true}.Validate())
	assert.NoError(t, registrar.SecDNSUpdate{Name: "a.de", MaxSigLife: 5}.Validate())
	is2005(t, registrar.SecDNSUpdate{Add: []registrar.DSData{ds()}}.Validate())
	is2005(t, registrar.SecDNSUpdate{Name: "a.de"}.Validate())
	is2005(t, registrar.SecDNSUpdate{Name: "a.de", RemAll: true, Rem: []registrar.DSData{ds()}}.Validate())
	is2005(t, registrar.SecDNSUpdate{Name: "a.de", Add: []registrar.DSData{{1, 1, 1, "x"}}}.Validate())
}
