//go:build unit

package profile

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestEuridBuiltinPollTemplates(t *testing.T) {
	p, err := Get("eurid")
	require.NoError(t, err)
	tm := p.PollTemplates()
	keys := make([]string, 0, len(tm))
	for k := range tm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	assert.Equal(t, []string{"contact_cleanup", "quarantine_purge", "registry_lock", "registry_unlock", "reinstate", "suspend"}, keys)
	require.NoError(t, store.ValidatePollTemplates(tm))
	for k, m := range p.Data().PollMessages {
		require.NotEmpty(t, m.Rules, k)
		for _, id := range m.Rules {
			_, ok := p.byID[id]
			assert.True(t, ok, "%s cites unknown rule %s", k, id)
		}
	}
}

func TestPollMessageUnknownRuleFailsLoad(t *testing.T) {
	d, err := parseData("x", []byte("name: x\npoll_messages:\n  suspend: {value: \"Domain {name}\", rules: [x.nope]}\n"))
	require.NoError(t, err)
	l := Ledger{Rules: []Rule{}}
	p := newProfile("x", d, l, nil)
	for _, id := range d.RuleRefs() {
		_, ok := p.byID[id]
		assert.False(t, ok)
	}
	_, err = parseData("x", []byte("name: x\npoll_messages:\n  suspend: {value: \"Domain {name}\"}\n"))
	require.Error(t, err)
}

func TestUserBaseEuridOverridesOneTemplate(t *testing.T) {
	p, err := ParseUser("t", []byte("name: acme\nbase: eurid\npoll_messages:\n  registry_lock: \"Locked {name}\"\n"))
	require.NoError(t, err)
	tm := p.PollTemplates()
	assert.Equal(t, "Locked {name}", tm["registry_lock"])
	assert.Len(t, tm, 6)
	assert.Contains(t, tm["suspend"], "was suspended")
}

func TestOtherBuiltinsNoPollTemplates(t *testing.T) {
	for _, n := range []string{"generic", "internetx", "nicat"} {
		p, err := Get(n)
		require.NoError(t, err)
		assert.Nil(t, p.PollTemplates(), n)
		assert.Nil(t, p.Defaults().PollTemplates, n)
	}
}
