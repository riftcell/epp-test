//go:build unit

package faults_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/doccheck"
)

// docSnippets lists every snippet that docs/how-to-fault-injection.md copies from a sample test.
var docSnippets = map[string]string{
	"runtimeFaults":        runtimeFaults,
	"loginScopedHang":      loginScopedHang,
	"loginScopeConflict":   loginScopeConflict,
	"inlineDisconnect":     inlineDisconnect,
	"perOpMalformed":       perOpMalformed,
	"randomDelay":          randomDelay,
	"loginDelay":           loginDelay,
	"loginDelayDisconnect": loginDelayDisconnect,
	"responseDelayOnly":    responseDelayOnly,
	"splitWrites":          splitWrites,
	"rriSplit":             "-split-writes " + rriSplit,
}

// localDir is the name of the maintainers' local notes directory; published docs must not mention it.
var localDir = "." + "plan" + "ning"

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

func TestDocSnippetsMatchSamples(t *testing.T) {
	doc := readDoc(t, "../../docs/how-to-fault-injection.md")
	for name, snippet := range docSnippets {
		assert.Contains(t, doc, snippet, "docs/how-to-fault-injection.md no longer contains the snippet %s", name)
	}
	assert.Contains(t, doc, "login_delay")
	assert.Contains(t, doc, "do not apply to the greeting")
	assert.Contains(t, doc, "session is dropped")
	assert.NotContains(t, doc, localDir)
}

// TestIndexedBlocksCoveredBySamples fails when a go, yaml or xml block in a fault section of the index equals no sample constant.
func TestIndexedBlocksCoveredBySamples(t *testing.T) {
	idx, err := doccheck.ParseIndex(readDoc(t, "../../docs/client-test-unblockers.md"))
	require.NoError(t, err)
	var consts []string
	for _, v := range docSnippets {
		consts = append(consts, strings.TrimSpace(v))
	}
	for _, ref := range doccheck.OwnedSections(idx, "faults") {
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
