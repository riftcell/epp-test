//go:build unit

package xsd_test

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

// TestDocSnippetsMatchSamples fails when the frames in the doc differ from the ones the sample tests send.
func TestDocSnippetsMatchSamples(t *testing.T) {
	doc := readDoc(t, "../../docs/how-to-xsd-validation.md")
	assert.Contains(t, doc, invalidHostCreate)
	assert.Contains(t, doc, rejectReply)
	for _, s := range []string{"--validate-requests", "--validate-responses", "--validate-responses-include-replay", "--xsd-dir",
		"epp_mock_xsd_failures_total", "WithValidation", "SchemaError", "validate:", "EPP_MOCK_XSD_DIR", "WithXSDDir"} {
		assert.Contains(t, doc, s)
	}
	assert.NotContains(t, doc, localDir)
}

// TestIndexedBlocksCoveredBySamples fails when a go, yaml or xml block in the XSD section of the index equals no sample constant.
func TestIndexedBlocksCoveredBySamples(t *testing.T) {
	idx, err := doccheck.ParseIndex(readDoc(t, "../../docs/client-test-unblockers.md"))
	require.NoError(t, err)
	var consts []string
	for _, v := range []string{invalidHostCreate, rejectReply, serverOptionSnippet, clientRefuseSnippet} {
		consts = append(consts, strings.TrimSpace(v))
	}
	for _, ref := range doccheck.OwnedSections(idx, "xsd") {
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
