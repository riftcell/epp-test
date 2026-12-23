//go:build unit

package registrar_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/registrar"
)

// Source: RFC 3915 section 4.2.5 (EPP <update> restore report), https://www.rfc-editor.org/rfc/rfc3915#section-4.2.5. The RFC text is the informative example; ICANN publishes the exact wording registrars must use, so this pins the example in section 4.2.5.
const (
	rfc3915Statement1 = "This registrar has not restored the Registered Name in order to assume the rights to use or sell the Registered Name for itself or for any third party."
	rfc3915Statement2 = "The information in this report is true to best of this registrar's knowledge, and this registrar acknowledges that intentionally supplying false information in this report shall constitute an incurable material breach of the Registry-Registrar Agreement."
)

func TestRestoreStatementsRFC3915(t *testing.T) {
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }

	assert.Equal(t, norm(rfc3915Statement1), norm(registrar.DefaultRestoreStatement1))
	assert.Equal(t, rfc3915Statement1, registrar.DefaultRestoreStatement1)
	assert.Equal(t, norm(rfc3915Statement2), norm(registrar.DefaultRestoreStatement2))
	assert.Equal(t, rfc3915Statement2, registrar.DefaultRestoreStatement2)

	r := registrar.RestoreReport{}.WithDefaults(time.Unix(0, 0))
	assert.Equal(t, rfc3915Statement1, r.Statements[0])
	assert.Equal(t, rfc3915Statement2, r.Statements[1])

	kept := registrar.RestoreReport{Statements: [2]string{"a", "b"}}.WithDefaults(time.Unix(0, 0))
	assert.Equal(t, [2]string{"a", "b"}, kept.Statements)
}
