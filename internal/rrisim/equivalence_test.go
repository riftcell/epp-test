//go:build unit

package rrisim

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mixedRegistry(t *testing.T) *Registry {
	r := newReg(t, Policy{FailingDomains: []string{"failed.de"}})
	seedContacts(t, r)
	for _, n := range []string{"uno1.de", "dos2.de", "failed.de", "guno1.de"} {
		require.Equal(t, "success", r.DomainCreate(create(n)).Result)
	}
	require.Equal(t, "success", r.DomainDelete(upd("guno1.de")).Result)
	return r
}

func snapshot(r *Registry) map[string]Domain {
	m := map[string]Domain{}
	for k, d := range r.domains {
		m[k] = d.clone()
	}
	return m
}

func TestSettleStepSizeIndependent(t *testing.T) {
	total := 31 * 24 * time.Hour
	partitions := map[string][]time.Duration{"one": {total}}
	hourly := make([]time.Duration, 31*24)
	for i := range hourly {
		hourly[i] = time.Hour
	}
	partitions["hourly"] = hourly
	partitions["uneven"] = []time.Duration{5 * time.Hour, 700 * time.Hour, total - 705*time.Hour}
	var base map[string]Domain
	for name, steps := range partitions {
		r := mixedRegistry(t)
		for _, s := range steps {
			_, err := r.AdvanceBy(s.String())
			require.NoError(t, err, name)
		}
		got := snapshot(r)
		require.Contains(t, got, "uno1.de")
		require.NotContains(t, got, "failed.de")
		require.NotContains(t, got, "guno1.de")
		if base == nil {
			base = got
			continue
		}
		require.True(t, reflect.DeepEqual(base, got), name)
	}
}

func TestEquivalenceAuthInfoExpiry(t *testing.T) {
	run := func(steps []time.Duration) string {
		r := mixedRegistry(t)
		h := hashOf("pw")
		require.Equal(t, "success", r.CreateAuthInfo1(ai1("uno1.de", h, "20270104")).Result)
		require.Equal(t, "success", r.CreateAuthInfo2(mkReq("DENIC-9", "domain", "uno1.de")).Result)
		require.Equal(t, "success", r.CreateAuthInfo1(ai1("failed.de", h, "20270120")).Result)
		for _, s := range steps {
			_, err := r.AdvanceBy(s.String())
			require.NoError(t, err)
		}
		st, err := r.State()
		require.NoError(t, err)
		b, err := json.Marshal(st)
		require.NoError(t, err)
		return string(b)
	}
	hourly := make([]time.Duration, 90*24)
	for i := range hourly {
		hourly[i] = time.Hour
	}
	a := run(hourly)
	assert.Equal(t, a, run([]time.Duration{90 * 24 * time.Hour}))
	assert.Equal(t, a, run([]time.Duration{72 * time.Hour, 18 * 24 * time.Hour, 69 * 24 * time.Hour}))
	assert.Contains(t, a, "authinfoexpire")
}
