//go:build unit

package denic

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestDENICAdapterDoesNotImplementEPPExtensions(t *testing.T) {
	_, ok := any(&DENICAdapter{}).(registrar.SecDNSManager)
	assert.False(t, ok)
	_, ok = any(&DENICAdapter{}).(registrar.RGPRestorer)
	assert.False(t, ok)
}
