//go:build unit

package registrar_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestSchemaErrorMessage(t *testing.T) {
	var err error = &registrar.SchemaError{Direction: "response", Element: "svTRID", Reason: "too short"}
	assert.Equal(t, "epp schema response: svTRID: too short", err.Error())
	var ee *registrar.EPPError
	assert.False(t, errors.As(err, &ee))
}
