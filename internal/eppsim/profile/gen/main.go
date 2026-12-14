// Command gen regenerates the ledger tables in docs/profiles/<name>.md (D-05).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/riftcell/epp-test/internal/eppsim/profile"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "profile gen:", err)
		os.Exit(1)
	}
}

func run() error {
	for _, name := range profile.Names() {
		if name == "generic" {
			continue
		}
		l, err := profile.LedgerFor(name)
		if err != nil {
			return fmt.Errorf("ledger %s: %w", name, err)
		}
		path := filepath.Join("..", "..", "..", "docs", "profiles", name+".md")
		old, err := os.ReadFile(path) //nolint:gosec // fixed repo path
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		doc, err := profile.SpliceDoc(string(old), profile.RenderTable(l))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if doc == string(old) {
			continue
		}
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil { //nolint:gosec // docs are world-readable
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}
