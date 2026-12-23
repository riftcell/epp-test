//go:build unit

package admin_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

// docSnippets maps each doc to the sample snippets it copies.
var docSnippets = map[string]map[string]string{
	"../../docs/how-to-seed-and-reset.md": {
		"eagerSettle":    eagerSettleSample,
		"registrarReset": registrarResetSample,
		"lookup":         lookupSample,
		"setPassword":    setPasswordSample,
		"adminStateless": adminStatelessSample,
	},
	"../../docs/how-to-polling.md": {
		"enqueuePayload": enqueuePayloadSample,
	},
	"../../docs/observability.md": {
		"sessions": sessionsSample,
		"logger":   loggerSample,
		"latency":  latencySample,
	},
}

func TestDocSnippetsMatchSamples(t *testing.T) {
	for path, snippets := range allSnippets() {
		doc := readDoc(t, path)
		for name, snippet := range snippets {
			assert.Contains(t, doc, snippet, "%s no longer contains the snippet %s", path, name)
		}
	}
}

func TestDocsDoNotMentionLocalNotes(t *testing.T) {
	for _, p := range []string{
		"docs/how-to-seed-and-reset.md", "docs/observability.md", "docs/how-to-testcontainers.md",
		"docs/how-to-dnssec-and-rgp.md", "docs/how-to-domains.md", "docs/architecture.md",
		"docs/TODO.md", "docs/client-test-unblockers.md", "CHANGELOG.md", "docs/how-to-polling.md",
		"docs/how-to-contacts.md", "docs/config-reference.md", "docs/profile-files.md", "docs/profiles/eurid.md",
		"docs/how-to-nicat-deletion.md", "docs/how-to-transfers.md", "docs/profiles/nicat.md", "docs/profiles/internetx.md",
	} {
		assert.NotContains(t, readDoc(t, "../../"+p), localDir, p)
	}
}
