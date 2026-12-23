//go:build unit

package rrisim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedemptionBoundary(t *testing.T) {
	r := setupDom(t, Policy{})
	r.DomainDelete(upd("example.de"))
	_, err := r.AdvanceBy("719h59m59s")
	require.NoError(t, err)
	assert.Contains(t, r.domains, "example.de")
	_, err = r.AdvanceBy("1s")
	require.NoError(t, err)
	assert.NotContains(t, r.domains, "example.de")
	// name free; anyone can create
	assert.Equal(t, "success", r.DomainCreate(create("example.de")).Result)
}

func TestFailedWindowEnds(t *testing.T) {
	r := setupDom(t, Policy{FailingDomains: []string{"example.de"}})
	_, err := r.AdvanceBy("30d")
	require.NoError(t, err)
	assert.NotContains(t, r.domains, "example.de")
}

func TestAdvanceErrors(t *testing.T) {
	r := newReg(t, Policy{})
	_, err := r.AdvanceBy("bogus")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid offset")
	_, err = r.AdvanceBy("-1d")
	assert.ErrorIs(t, err, ErrNegativeDuration)
}

func TestSetClock(t *testing.T) {
	r := setupDom(t, Policy{})
	r.DomainDelete(upd("example.de"))
	start := r.Now()
	_, err := r.SetClock(start.Add(31 * 24 * time.Hour))
	require.NoError(t, err)
	assert.NotContains(t, r.domains, "example.de")
	_, err = r.SetClock(start)
	require.NoError(t, err)
	assert.NotContains(t, r.domains, "example.de")
	require.NoError(t, r.Settle())
}
