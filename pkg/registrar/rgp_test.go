//go:build unit

package registrar_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestRestoreReportWithDefaults(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	r := registrar.RestoreReport{PreData: "pre", PostData: "post", ResReason: "why"}.WithDefaults(now)
	assert.Equal(t, now.UTC(), r.ResTime)
	assert.Equal(t, registrar.DefaultRestoreStatement1, r.Statements[0])
	assert.Equal(t, registrar.DefaultRestoreStatement2, r.Statements[1])
	assert.True(t, r.DelTime.IsZero())
	assert.Equal(t, "pre", r.PreData)

	rt := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	r2 := registrar.RestoreReport{ResTime: rt, Statements: [2]string{"a", "b"}}.WithDefaults(now)
	assert.Equal(t, rt, r2.ResTime)
	assert.Equal(t, [2]string{"a", "b"}, r2.Statements)
	assert.Empty(t, r2.PreData)
	assert.Empty(t, r2.ResReason)
}
