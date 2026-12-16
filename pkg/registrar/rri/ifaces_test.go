//go:build unit

package rri

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestRRIAdapterDoesNotImplementEPPExtensions(t *testing.T) {
	_, ok := any(&RRIAdapter{}).(registrar.SecDNSManager)
	assert.False(t, ok)
	_, ok = any(&RRIAdapter{}).(registrar.RGPRestorer)
	assert.False(t, ok)
}
