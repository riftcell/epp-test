//go:build unit

package profile

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestNicatCaseDomainInfoExt(t *testing.T) {
	p, env := nicatProfile(t)
	at := time.Date(2026, 2, 5, 10, 0, 0, 0, time.UTC)
	assert.Empty(t, p.hooks.DomainInfoExt(p, env, store.DomainView{}))

	head := `<verification:infData xmlns:verification="http://www.nic.at/xsd/at-ext-verification-1.0"><verification:status s="`
	tail := `"/><verification:actionDate>2026-02-05T10:00:00Z</verification:actionDate></verification:infData>`
	got := p.hooks.DomainInfoExt(p, env, store.DomainView{Case: &store.CaseView{ActionDate: at}})
	assert.Equal(t, head+"pending"+tail, got)
	got = p.hooks.DomainInfoExt(p, env, store.DomainView{Case: &store.CaseView{Held: true, ActionDate: at}})
	assert.Equal(t, head+"serverHold"+tail, got)

	env.Emit = func(string) bool { return false }
	assert.Empty(t, p.hooks.DomainInfoExt(p, env, store.DomainView{Case: &store.CaseView{ActionDate: at}}))
}

func TestNicatCaseContactInfoExt(t *testing.T) {
	p, env := nicatProfile(t)
	at := time.Date(2026, 2, 5, 10, 0, 0, 0, time.UTC)
	plain := p.hooks.ContactInfoExt(p, env, store.Contact{})
	assert.Contains(t, plain, `<verification:status s="none"/>`)
	assert.NotContains(t, plain, "actionDate")

	cv := store.ContactCaseView{Held: true, ActionDate: at}
	got := p.hooks.ContactInfoExt(p, env, store.Contact{Case: &cv})
	assert.Contains(t, got, `<verification:status s="serverHold"/><verification:actionDate>2026-02-05T10:00:00Z</verification:actionDate></verification:infData>`)
}

func TestCaseDefaultsPerProfile(t *testing.T) {
	n, err := Get("nicat")
	require.NoError(t, err)
	assert.Equal(t, store.CaseDefaults{Deactivate: 21 * 24 * time.Hour, DeleteAfterHold: 30 * 24 * time.Hour}, n.CaseDefaults())
	for _, name := range []string{"generic", "eurid", "internetx"} {
		p, err := Get(name)
		require.NoError(t, err)
		assert.Equal(t, store.CaseDefaults{}, p.CaseDefaults(), name)
	}
}
