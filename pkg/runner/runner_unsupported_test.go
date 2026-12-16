//go:build unit

package runner

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestAssertExpectUnsupported(t *testing.T) {
	unsup := registrar.ErrUnsupported

	ok, err := assertExpect(nil, nil, unsup)
	assert.False(t, ok)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expect: {unsupported: true}")

	ok, err = assertExpect(&Expect{Unsupported: true}, nil, unsup)
	assert.True(t, ok)
	assert.NoError(t, err)

	ok, err = assertExpect(&Expect{Unsupported: true}, nil, nil)
	assert.False(t, ok)
	assert.Error(t, err)

	ok, err = assertExpect(&Expect{Unsupported: true}, nil, errors.New("boom"))
	assert.False(t, ok)
	assert.Error(t, err)

	ok, err = assertExpect(&Expect{Code: 1000}, nil, unsup)
	assert.False(t, ok)
	assert.Error(t, err)
}

func TestFindFieldDotted(t *testing.T) {
	m := map[string]any{
		"SecDNS": map[string]any{
			"MaxSigLife": float64(604800),
			"DS":         []any{map[string]any{"KeyTag": float64(12345)}},
		},
		"RGPStatus": []any{"redemptionPeriod"},
		"a.b":       "literal",
	}
	v, ok := findField(m, "SecDNS.MaxSigLife")
	assert.True(t, ok)
	assert.Equal(t, float64(604800), v)
	v, ok = findField(m, "secdns.ds.0.keytag")
	assert.True(t, ok)
	assert.Equal(t, float64(12345), v)
	v, ok = findField(m, "RGPStatus.0")
	assert.True(t, ok)
	assert.Equal(t, "redemptionPeriod", v)
	v, ok = findField(m, "a.b")
	assert.True(t, ok)
	assert.Equal(t, "literal", v)
	for _, k := range []string{"SecDNS.Nope", "RGPStatus.5", "RGPStatus.x", "RGPStatus.0.z", "Nope.x"} {
		_, ok = findField(m, k)
		assert.False(t, ok, k)
	}
}

func TestAssertExpectDottedFields(t *testing.T) {
	res := registrar.DomainResult{
		SecDNS:    &registrar.SecDNSInfo{MaxSigLife: 604800, DS: []registrar.DSData{{KeyTag: 12345}}},
		RGPStatus: []string{"redemptionPeriod"},
	}
	ok, err := assertExpect(&Expect{Code: 1000, Fields: map[string]any{
		"SecDNS.MaxSigLife": 604800, "SecDNS.DS.0.KeyTag": 12345, "RGPStatus.0": "redemptionPeriod",
	}}, res, nil)
	assert.True(t, ok)
	assert.NoError(t, err)
}
