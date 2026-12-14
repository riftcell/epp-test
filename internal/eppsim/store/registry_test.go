//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

func newReg(t *testing.T, o Options) *Registry {
	t.Helper()
	start, err := time.Parse(time.RFC3339, "2026-01-15T10:00:00Z")
	require.NoError(t, err)
	o.Clock = simtime.New(start)
	return New(o)
}

func TestPRNGDeterminism(t *testing.T) {
	a := newReg(t, Options{Seed: 7, Stream: 1})
	b := newReg(t, Options{Seed: 7, Stream: 1})
	c := newReg(t, Options{Seed: 7, Stream: 2})
	var sa, sb, sc []string
	for range 5 {
		sa = append(sa, a.newAuthInfo())
		sb = append(sb, b.newAuthInfo())
		sc = append(sc, c.newAuthInfo())
	}
	assert.Equal(t, sa, sb)
	assert.NotEqual(t, sa, sc)
	assert.Len(t, sa[0], 16)
}

func TestCheckLimit(t *testing.T) {
	r := newReg(t, Options{MaxObjects: 2})
	require.NoError(t, r.checkLimit())
	r.domains["a.example"] = &Domain{}
	r.domains["b.example"] = &Domain{}
	var e *Error
	require.ErrorAs(t, r.checkLimit(), &e)
	assert.Equal(t, KindLimit, e.Kind)

	u := newReg(t, Options{})
	u.domains["a.example"] = &Domain{}
	assert.NoError(t, u.checkLimit())
}

func TestApplyStatusChange(t *testing.T) {
	got, err := applyStatusChange(nil, []string{"clientUpdateProhibited"}, nil, ContactClientStatuses)
	require.NoError(t, err)
	assert.Equal(t, []string{"clientUpdateProhibited"}, got)

	kind := func(cur, add, rem []string) Kind {
		_, err := applyStatusChange(cur, add, rem, ContactClientStatuses)
		var e *Error
		require.ErrorAs(t, err, &e)
		return e.Kind
	}
	assert.Equal(t, KindPolicy, kind(nil, []string{"serverHold"}, nil))
	assert.Equal(t, KindSyntax, kind(nil, []string{"bogus"}, nil))
	assert.Equal(t, KindPolicy, kind([]string{"clientUpdateProhibited"}, []string{"clientUpdateProhibited"}, nil))
	assert.Equal(t, KindPolicy, kind(nil, nil, []string{"clientUpdateProhibited"}))

	got, err = applyStatusChange([]string{"clientUpdateProhibited"}, []string{"clientDeleteProhibited"}, nil, ContactClientStatuses)
	require.NoError(t, err)
	assert.Equal(t, []string{"clientDeleteProhibited", "clientUpdateProhibited"}, got)
}
