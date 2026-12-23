//go:build unit

package rri_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/doccheck"
)

// localDir names the local notes directory without spelling it out; docs tests assert committed docs never mention it.
var localDir = "." + "plan" + "ning"

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

// docSnippets maps each doc to the sample snippets it copies.
var docSnippets = map[string]map[string]string{
	"../../docs/how-to-denic-rri.md": {
		"authInfo1":        authInfo1Sample,
		"authInfo2":        authInfo2Sample,
		"chprov":           chProvSample,
		"queueSeed":        queueSeedSample,
		"dnskey":           dnskeySample,
		"verificationSeed": verificationSeedSample,
	},
}

func TestDocSnippetsMatchSamples(t *testing.T) {
	for path, snippets := range docSnippets {
		doc := readDoc(t, path)
		for name, snippet := range snippets {
			assert.Contains(t, doc, snippet, "%s no longer contains the snippet %s", path, name)
		}
	}
}

func TestDocsDoNotMentionLocalNotes(t *testing.T) {
	for _, p := range []string{
		"docs/how-to-denic-rri.md", "docs/denic-rri-stateful-ledger.md", "docs/client-test-unblockers.md",
		"docs/how-to-testcontainers.md", "docs/observability.md", "docs/how-to-seed-and-reset.md",
		"docs/TODO.md", "CHANGELOG.md",
	} {
		assert.NotContains(t, readDoc(t, "../../"+p), localDir, p)
	}
}

// TestIndexedBlocksCoveredBySamples fails when a go, yaml or xml block in an RRI section of the index equals no sample constant.
func TestIndexedBlocksCoveredBySamples(t *testing.T) {
	idx, err := doccheck.ParseIndex(readDoc(t, "../../docs/client-test-unblockers.md"))
	require.NoError(t, err)
	var consts []string
	for _, snippets := range docSnippets {
		for _, v := range snippets {
			consts = append(consts, strings.TrimSpace(v))
		}
	}
	for _, ref := range doccheck.OwnedSections(idx, "rri") {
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
