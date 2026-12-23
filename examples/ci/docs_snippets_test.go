//go:build unit

package ci_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/doccheck"
)

// localDir is the name of the maintainers' local notes directory; published docs must not mention it.
var localDir = "." + "plan" + "ning"

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

func TestDockerMockDocSnippets(t *testing.T) {
	doc := readDoc(t, "../../docs/how-to-docker-mock.md")
	assert.Contains(t, doc, "healthcheck -addr")
	assert.Contains(t, doc, "/run/epp-mock")
	assert.Contains(t, doc, "EPP_MOCK_ADDR")
	assert.Contains(t, doc, healthcheckCmd)
	assert.Contains(t, doc, strings.TrimSpace(seedYAML))
	for _, want := range []string{"EPP_MOCK_SEED_YAML", "EPP_MOCK_TLS_CERT", "EPP_MOCK_TLS_KEY", "EPP_MOCK_CA_FILE", "/ca.pem", "base64 -w0"} {
		assert.Contains(t, doc, want)
	}
	assert.NotContains(t, doc, "has no HEALTHCHECK")
	assert.NotContains(t, doc, localDir)
}

func TestTestcontainersDocSnippets(t *testing.T) {
	doc := readDoc(t, "../../docs/how-to-testcontainers.md")
	assert.Contains(t, doc, "pkg/mock/admin")
	assert.Contains(t, doc, adminClientSnippet)
	assert.Contains(t, doc, "WithSeedYAML")
	assert.Contains(t, doc, "WithTLSFiles")
	assert.NotContains(t, doc, localDir)
}

func TestAdminFaultsYAMLDocumented(t *testing.T) {
	doc := readDoc(t, "../../docs/how-to-testcontainers.md")
	assert.Contains(t, doc, strings.TrimSpace(adminFaultsYAML))
}

func TestSeedDocsMentionNewEndpoints(t *testing.T) {
	doc := readDoc(t, "../../docs/how-to-seed-and-reset.md")
	for _, want := range []string{"/faults", "/ca.pem", "EPP_MOCK_SEED_YAML"} {
		assert.Contains(t, doc, want)
	}
	assert.NotContains(t, doc, localDir)
}

// TestIndexedBlocksCoveredBySamples fails when a go, yaml or xml block in a CI or container section of the index equals no sample constant.
func TestIndexedBlocksCoveredBySamples(t *testing.T) {
	idx, err := doccheck.ParseIndex(readDoc(t, "../../docs/client-test-unblockers.md"))
	require.NoError(t, err)
	var consts []string
	for _, v := range []string{healthcheckCmd, seedYAML, composeHealthcheckYAML, servicesSeedYAML, adminClientSnippet, adminFaultsYAML} {
		consts = append(consts, strings.TrimSpace(v))
	}
	for _, ref := range doccheck.OwnedSections(idx, "ci") {
		md := readDoc(t, "../../docs/"+ref.DocFile)
		body, ok := doccheck.Section(md, ref.Anchor)
		if !ok {
			t.Errorf("docs/%s has no section #%s", ref.DocFile, ref.Anchor)
			continue
		}
		for _, p := range doccheck.CheckBlocks(body, consts) {
			t.Errorf("docs/%s#%s: %s", ref.DocFile, ref.Anchor, p)
		}
	}
}
