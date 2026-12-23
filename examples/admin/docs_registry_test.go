//go:build unit

package admin_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/doccheck"
)

// extraSnippets lets each doc plan register constants from its own file without editing docs_snippets_test.go.
var extraSnippets = map[string]map[string]string{}

func registerSnippets(doc string, snippets map[string]string) {
	if extraSnippets[doc] == nil {
		extraSnippets[doc] = map[string]string{}
	}
	for k, v := range snippets {
		extraSnippets[doc][k] = v
	}
}

// allSnippets is the union of docSnippets and extraSnippets, without mutating either.
func allSnippets() map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, src := range []map[string]map[string]string{docSnippets, extraSnippets} {
		for doc, m := range src {
			if out[doc] == nil {
				out[doc] = map[string]string{}
			}
			for k, v := range m {
				out[doc][k] = v
			}
		}
	}
	return out
}

func allConstants() []string {
	var out []string
	for _, m := range allSnippets() {
		for _, v := range m {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

func TestIndexedBlocksCoveredBySamples(t *testing.T) {
	idx, err := doccheck.ParseIndex(readDoc(t, "../../docs/client-test-unblockers.md"))
	require.NoError(t, err)
	consts := allConstants()
	for _, ref := range doccheck.OwnedSections(idx, "admin") {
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
