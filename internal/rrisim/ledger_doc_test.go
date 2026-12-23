//go:build unit

package rrisim

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateLedgerDoc = flag.Bool("update", false, "rewrite the generated block in docs/denic-rri-stateful-ledger.md")

const (
	ledgerDocPath  = "../../docs/denic-rri-stateful-ledger.md"
	ledgerStartTag = "<!-- ledger:codes:start -->"
	ledgerEndTag   = "<!-- ledger:codes:end -->"
)

// TestLedgerDoc keeps the generated message-code table in the ledger document
// identical to LedgerMarkdown().
func TestLedgerDoc(t *testing.T) {
	raw, err := os.ReadFile(ledgerDocPath)
	require.NoError(t, err)
	doc := string(raw)
	s := strings.Index(doc, ledgerStartTag)
	e := strings.Index(doc, ledgerEndTag)
	require.True(t, s >= 0 && e > s, "ledger markers missing in %s", ledgerDocPath)
	head := doc[:s+len(ledgerStartTag)]
	tail := doc[e:]
	want := head + "\n" + LedgerMarkdown() + tail
	if *updateLedgerDoc {
		require.NoError(t, os.WriteFile(ledgerDocPath, []byte(want), 0o644))
		return
	}
	require.Equal(t, want, doc,
		"the code table in %s is out of date; regenerate it with: go test -tags unit -run TestLedgerDoc ./internal/rrisim/ -update", ledgerDocPath)
}
