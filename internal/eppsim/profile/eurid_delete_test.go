//go:build unit

package profile

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func delFrame(ns, inner string) []byte {
	return euridFrame(`<domain-ext:delete xmlns:domain-ext="` + ns + `">` + inner + `</domain-ext:delete>`)
}

const (
	canonExt = "urn:ietf:params:xml:ns:domain-ext-2.4"
	aliasExt = "http://www.eurid.eu/xml/epp/domain-ext-2.6"
)

func TestEuridPreDomainDelete(t *testing.T) {
	p, err := Get("eurid")
	require.NoError(t, err)
	opts, spec := p.PreDomainDelete(Env{}, euridFrame(""))
	assert.Nil(t, spec)
	assert.Equal(t, store.DeleteOptions{}, opts)

	want := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, ns := range []string{canonExt, aliasExt} {
		opts, spec = p.PreDomainDelete(Env{}, delFrame(ns, `<domain-ext:schedule><domain-ext:delDate>2027-03-01</domain-ext:delDate></domain-ext:schedule>`))
		require.Nil(t, spec)
		require.NotNil(t, opts.Schedule)
		assert.True(t, want.Equal(*opts.Schedule))
	}
	opts, spec = p.PreDomainDelete(Env{}, delFrame(canonExt, `<domain-ext:schedule><domain-ext:delDate>2027-03-01T02:00:00+02:00</domain-ext:delDate></domain-ext:schedule>`))
	require.Nil(t, spec)
	assert.True(t, want.Equal(*opts.Schedule))
	assert.Equal(t, time.UTC, opts.Schedule.Location())

	opts, spec = p.PreDomainDelete(Env{}, delFrame(canonExt, `<domain-ext:cancel/>`))
	require.Nil(t, spec)
	assert.True(t, opts.Cancel)

	for _, tc := range []struct {
		inner string
		code  result.Code
	}{
		{``, result.CodeParamMissing},
		{`<domain-ext:schedule/>`, result.CodeParamMissing},
		{`<domain-ext:schedule><domain-ext:delDate>garbage</domain-ext:delDate></domain-ext:schedule>`, result.CodeParamSyntax},
		{`<domain-ext:schedule><domain-ext:delDate>2027-03-01</domain-ext:delDate></domain-ext:schedule><domain-ext:cancel/>`, result.CodeSyntaxError},
	} {
		_, spec = p.PreDomainDelete(Env{}, delFrame(canonExt, tc.inner))
		require.NotNil(t, spec, tc.inner)
		assert.Equal(t, tc.code, spec.Code, tc.inner)
	}
}

func TestEuridDomainInfoExt(t *testing.T) {
	p, err := Get("eurid")
	require.NoError(t, err)
	d := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "", p.DomainInfoExt(Env{}, store.DomainView{}))
	sched := p.DomainInfoExt(Env{}, store.DomainView{ScheduledDelete: d})
	assert.Equal(t, `<domain-ext:infData xmlns:domain-ext="`+canonExt+`"><domain-ext:deletionDate>2027-03-01T00:00:00Z</domain-ext:deletionDate></domain-ext:infData>`, sched)
	e := d.Add(960 * time.Hour)
	q := p.DomainInfoExt(Env{ExtForm: func(string) string { return aliasExt }}, store.DomainView{Quarantined: true, QuarantineStart: d, QuarantineEnd: e})
	assert.Equal(t, `<domain-ext:infData xmlns:domain-ext="`+aliasExt+`"><domain-ext:quarantined>true</domain-ext:quarantined>`+
		`<domain-ext:availableDate>2027-04-10T00:00:00Z</domain-ext:availableDate><domain-ext:deletionDate>2027-03-01T00:00:00Z</domain-ext:deletionDate></domain-ext:infData>`, q)
	assert.Equal(t, "", p.DomainInfoExt(Env{Emit: func(string) bool { return false }}, store.DomainView{ScheduledDelete: d}))

	for _, n := range []string{"generic", "nicat", "internetx"} {
		g, err := Get(n)
		require.NoError(t, err)
		o, s := g.PreDomainDelete(Env{}, delFrame(canonExt, `<domain-ext:cancel/>`))
		assert.Nil(t, s)
		assert.Equal(t, store.DeleteOptions{}, o)
		assert.Equal(t, "", g.DomainInfoExt(Env{}, store.DomainView{ScheduledDelete: d}))
	}
}
