//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestServerVerificationCase(t *testing.T) {
	cfg := ctlCfg(mustSeed(t, lockSeedYAML))
	cfg.StateScope = ScopeRegistrar
	s := New(cfg)

	dl := func(d time.Duration) store.CaseDeadline { return store.CaseDeadline{After: d} }
	vc, err := s.OpenVerificationCase("u", "seeded.example", dl(24*time.Hour), dl(48*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, ctlStart.Add(24*time.Hour), vc.Deactivate)

	var se *store.Error
	_, err = s.OpenVerificationCase("u", "seeded.example", dl(time.Hour), dl(2*time.Hour))
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindPolicy, se.Kind)

	_, err = s.OpenVerificationCase("u", "nope.example", dl(time.Hour), dl(2*time.Hour))
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindNotFound, se.Kind)

	_, err = s.OpenVerificationCase("", "seeded.example", dl(time.Hour), dl(2*time.Hour))
	assert.ErrorIs(t, err, ErrNeedRegistrar)

	require.NoError(t, s.ReportVerificationCase("u", "seeded.example"))
	err = s.ReportVerificationCase("u", "seeded.example")
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindNotFound, se.Kind)

	// no deadlines and no profile defaults
	_, err = s.OpenVerificationCase("u", "seeded.example", store.CaseDeadline{}, store.CaseDeadline{})
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindMissing, se.Kind)
}
