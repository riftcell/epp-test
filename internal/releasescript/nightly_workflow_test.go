//go:build unit

package releasescript_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNightlyTriggers(t *testing.T) {
	wf, _ := loadWorkflow(t, "nightly.yml")
	for _, k := range []string{"schedule", "workflow_dispatch", "workflow_run"} {
		assert.Contains(t, wf.On, k)
	}
	assert.NotContains(t, wf.On, "push")
	assert.NotContains(t, wf.On, "pull_request")

	run, ok := wf.On["workflow_run"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"Release"}, run["workflows"])
	assert.Equal(t, []any{"completed"}, run["types"])

	sched, ok := wf.On["schedule"].([]any)
	require.True(t, ok)
	require.Len(t, sched, 1)
	cron, _ := sched[0].(map[string]any)["cron"].(string)
	fields := strings.Fields(cron)
	require.Len(t, fields, 5, cron)
	assert.Equal(t, "1", fields[4], "weekly: day-of-week must be fixed")
}

func TestNightlyJobChain(t *testing.T) {
	wf, _ := loadWorkflow(t, "nightly.yml")
	assert.Contains(t, jobNeeds(wf.Jobs["test"]), "gate")
	assert.ElementsMatch(t, []string{"gate", "test"}, jobNeeds(wf.Jobs["report"]))
	assert.Contains(t, wf.Jobs["test"].If, "needs.gate.outputs.run == 'true'")
	assert.Contains(t, wf.Jobs["report"].If, "always()")
}

// Only the optional read-only pull token is allowed (anonymous pulls from runner IPs are refused).
func TestNightlyNoSecrets(t *testing.T) {
	_, raw := loadWorkflow(t, "nightly.yml")
	for _, m := range secretRef.FindAllStringSubmatch(raw, -1) {
		assert.True(t, pullSecrets[m[1]], "nightly.yml must not use secrets.%s", m[1])
	}
	assert.NotContains(t, raw, "DOCKERHUB_TOKEN }}")
}

func TestNightlyPermissions(t *testing.T) {
	wf, _ := loadWorkflow(t, "nightly.yml")
	assert.Equal(t, map[string]string{"contents": "read", "issues": "write"}, wf.Permissions)
}

func TestNightlyChecksOutTag(t *testing.T) {
	wf, _ := loadWorkflow(t, "nightly.yml")
	found := false
	for _, s := range wf.Jobs["test"].Steps {
		uses, _ := s["uses"].(string)
		if !strings.HasPrefix(uses, "actions/checkout@") {
			continue
		}
		with, _ := s["with"].(map[string]any)
		if ref, _ := with["ref"].(string); strings.Contains(ref, "needs.gate.outputs.tag") {
			found = true
		}
	}
	assert.True(t, found, "test job must check out needs.gate.outputs.tag")
}

func TestNightlyUsesSharedScripts(t *testing.T) {
	_, raw := loadWorkflow(t, "nightly.yml")
	for _, want := range []string{"scripts/nightly-gate.sh", "make test-testcontainers", "imagetools inspect", "nightly-failure", "gh issue close"} {
		assert.Contains(t, raw, want)
	}
	assert.GreaterOrEqual(t, strings.Count(raw, "scripts/smoke-image.sh"), 2, "both smoke modes")
	for _, mode := range []string{"stateful", "stateless"} {
		assert.Contains(t, raw, fmt.Sprintf(`scripts/smoke-image.sh "$IMAGE:$TAG" %s`, mode))
	}
}

func TestNightlyNoRCImage(t *testing.T) {
	_, raw := loadWorkflow(t, "nightly.yml")
	assert.NotContains(t, raw, "-rc")
}
