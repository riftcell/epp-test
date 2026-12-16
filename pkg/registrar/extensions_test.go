//go:build unit

package registrar_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestNamespaceConstantsMatchMock(t *testing.T) {
	assert.Equal(t, command.NSSecDNS, registrar.SecDNSNS)
	assert.Equal(t, command.NSRGP, registrar.RGPNS)
}

func TestErrUnsupportedIsPlainSentinel(t *testing.T) {
	var e *registrar.EPPError
	assert.NotErrorAs(t, registrar.ErrUnsupported, &e)
}
