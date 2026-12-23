//go:build unit

package releasescript_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEppmockTagWorkflow(t *testing.T) {
	wf, raw := loadWorkflow(t, "eppmock-tag.yml")

	require.Len(t, wf.On, 1, "only one trigger")
	_, ok := wf.On["workflow_dispatch"]
	require.True(t, ok, "trigger must be workflow_dispatch")

	require.Contains(t, wf.Jobs, "tag")
	for name, j := range wf.Jobs {
		if name == "tag" {
			assert.Equal(t, "write", j.Permissions["contents"])
		} else {
			assert.NotEqual(t, "write", j.Permissions["contents"], "job %s must not write", name)
		}
	}
	assert.NotEqual(t, "write", wf.Permissions["contents"])
	assert.Contains(t, wf.Jobs["tag"].If, "refs/heads/main")

	for _, bad := range []string{"secrets.", "imagetools", ":latest", "docker "} {
		assert.NotContains(t, raw, bad)
	}
	assert.Contains(t, raw, "eppmock-tag-guard.sh")
	assert.Contains(t, raw, "release-info.sh")

	guard, tag := -1, -1
	for i, s := range wf.Jobs["tag"].Steps {
		run := fmt.Sprint(s["run"])
		if strings.Contains(run, "eppmock-tag-guard.sh") && guard < 0 {
			guard = i
		}
		if strings.Contains(run, "git tag") || strings.Contains(run, "git push") {
			tag = i
		}
	}
	require.GreaterOrEqual(t, guard, 0, "guard step missing")
	require.GreaterOrEqual(t, tag, 0, "tag step missing")
	assert.Less(t, guard, tag, "guard must run before the tag is created")
}
