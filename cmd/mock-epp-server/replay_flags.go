package main

import (
	"fmt"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

const (
	envReplay       = "EPP_MOCK_REPLAY"
	envReplayStrict = "EPP_MOCK_REPLAY_STRICT"
)

// loadReplay loads and lints a replay recording (D-17): findings become warning lines; an unredacted file gets a
// loud warning and still runs (local debugging); only a parse error fails startup.
func loadReplay(path string) (*record.Recording, []string, error) {
	if path == "" {
		return nil, nil, nil
	}
	rec, err := record.LoadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("replay: %w", err)
	}
	var warns []string
	if !rec.Redacted {
		warns = append(warns, fmt.Sprintf("WARNING: replay recording %s is NOT redacted (redacted: false); it may contain credentials and personal data. Never commit it.", path))
	}
	for _, f := range record.Lint(rec) {
		if f.Rule == "header-unredacted" {
			continue // covered by the loud WARNING above
		}
		warns = append(warns, "warning: recording lint: "+f.String())
	}
	return rec, warns, nil
}
