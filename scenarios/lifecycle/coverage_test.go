//go:build unit

package lifecycle_test

import (
	"fmt"
	"slices"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/pkg/runner"
)

// missingCoverage returns "<setting>: <rule id>" for every rule id of an active default that covers does not list.
func missingCoverage(active map[string][]string, covers []string) []string {
	var out []string
	for setting, ids := range active {
		for _, id := range ids {
			if !slices.Contains(covers, id) {
				out = append(out, fmt.Sprintf("%s: %s", setting, id))
			}
		}
	}
	sort.Strings(out)
	return out
}

func TestMissingCoverage(t *testing.T) {
	active := map[string][]string{"exdate-mode": {"a.b.c"}, "rgp": {"a.b.d", "a.b.e"}}

	assert.Empty(t, missingCoverage(active, []string{"a.b.c", "a.b.d", "a.b.e"}))
	assert.Equal(t, []string{"rgp: a.b.e"}, missingCoverage(active, []string{"a.b.c", "a.b.d"}))
	assert.Equal(t, []string{"exdate-mode: a.b.c", "rgp: a.b.d", "rgp: a.b.e"}, missingCoverage(active, nil))
}

// TestPacksCoverEveryLifecycleDefault fails when a non-off default of a built-in lifecycle set has no covering pack step.
func TestPacksCoverEveryLifecycleDefault(t *testing.T) {
	for _, name := range []string{"nicat", "internetx", "eurid"} {
		t.Run(name, func(t *testing.T) {
			sc, err := runner.LoadScenario(name + ".yaml")
			require.NoError(t, err)

			p, err := profile.Get(name)
			require.NoError(t, err)
			set := p.LifecycleSet()
			require.NotNil(t, set, "profile %s has no lifecycle set", name)
			active := set.Active()
			require.NotEmpty(t, active)

			ledger, err := profile.LedgerFor(name)
			require.NoError(t, err)
			rules := map[string]profile.Confidence{}
			for _, r := range ledger.Rules {
				rules[r.ID] = r.Confidence
			}

			for setting, ids := range active {
				assert.NotEmpty(t, ids, "setting %q of profile %s is on but cites no ledger rule", setting, name)
			}
			for _, m := range missingCoverage(active, sc.Covers) {
				t.Errorf("%s.yaml has no covering step group for %s: add the rule id to covers and a step group that exercises it", name, m)
			}
			for _, id := range sc.Covers {
				conf, ok := rules[id]
				if !assert.True(t, ok, "%s.yaml covers %q which is not in the %s ledger", name, id, name) {
					continue
				}
				assert.NotEqual(t, profile.Verified, conf, "%s.yaml covers %q which is marked verified", name, id)
			}
		})
	}
}
