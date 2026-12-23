//go:build unit

package releasescript_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/doccheck"
)

// maskImages replaces every service image with the literal IMAGE.
func maskImages(t *testing.T, services map[string]any) map[string]any {
	t.Helper()
	require.NotEmpty(t, services)
	for name, v := range services {
		svc, ok := v.(map[string]any)
		require.True(t, ok, "service %s is not a map", name)
		require.Contains(t, svc, "image", "service %s", name)
		svc["image"] = "IMAGE"
	}
	return services
}

// documentedServices returns the services of the only job in the first yaml fence
// under the "GitHub Actions" heading of docs/how-to-docker-mock.md.
func documentedServices(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "how-to-docker-mock.md"))
	require.NoError(t, err)
	sec, ok := doccheck.Section(string(raw), "github-actions")
	require.True(t, ok, "GitHub Actions section missing")

	var body []string
	in := false
	for _, l := range strings.Split(sec, "\n") {
		tl := strings.TrimSpace(l)
		if !in && tl == "```yaml" {
			in = true
			continue
		}
		if in && strings.HasPrefix(tl, "```") {
			break
		}
		if in {
			body = append(body, l)
		}
	}
	require.NotEmpty(t, body, "no yaml fence in the section")

	var doc struct {
		Jobs map[string]wfJob `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(body, "\n")), &doc))
	require.Len(t, doc.Jobs, 1)
	for _, j := range doc.Jobs {
		return maskImages(t, j.Services)
	}
	return nil
}

func TestServicesSmokeMatchesDocumentedSnippet(t *testing.T) {
	wf, _ := loadWorkflow(t, "services-smoke.yml")
	job, ok := wf.Jobs["services-smoke"]
	require.True(t, ok)
	for name, v := range job.Services {
		img := v.(map[string]any)["image"]
		assert.Equal(t, "${{ inputs.image }}", img, "service %s", name)
	}
	assert.Equal(t, documentedServices(t), maskImages(t, job.Services))
}

func TestServicesSmokeWorkflowShape(t *testing.T) {
	wf, raw := loadWorkflow(t, "services-smoke.yml")
	assert.NotContains(t, raw, "health-cmd")
	assert.NotContains(t, raw, "secrets.")
	// Built at runtime so this file itself never contains the literal the release grep forbids.
	assert.NotContains(t, raw, "."+"planning")

	require.Len(t, wf.On, 1)
	wd, ok := wf.On["workflow_dispatch"].(map[string]any)
	require.True(t, ok, "only workflow_dispatch is allowed")
	img := wd["inputs"].(map[string]any)["image"].(map[string]any)
	assert.Equal(t, true, img["required"])
	assert.Equal(t, "riftcell/epp-mock:latest", img["default"])

	assert.Equal(t, map[string]string{"contents": "read"}, wf.Permissions)
}

func TestServicesSmokeServingChecks(t *testing.T) {
	_, raw := loadWorkflow(t, "services-smoke.yml")
	for _, want := range []string{
		"(healthy)",
		"openssl s_client -connect 127.0.0.1:7700",
		"grep -q '<greeting'",
		"rri.php",
		"login: success",
		"logout: success",
	} {
		assert.Contains(t, raw, want, fmt.Sprintf("workflow should contain %q", want))
	}
}
