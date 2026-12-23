//go:build unit

package xml

import (
	"os"
	"regexp"
	"testing"
)

// TestUpstreamReviewTripwire fails when the Go minor in go.mod moves past the
// one this copy was last reviewed against, forcing a diff against the stdlib.
func TestUpstreamReviewTripwire(t *testing.T) {
	up, err := os.ReadFile("UPSTREAM")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^Commit: [0-9a-f]{40}$`).Match(up) {
		t.Fatal("UPSTREAM lacks a 40-hex Commit: line")
	}
	rev := regexp.MustCompile(`(?m)^Reviewed against Go: (1\.\d+)\s*$`).FindSubmatch(up)
	if rev == nil {
		t.Fatal("UPSTREAM lacks a Reviewed against Go: 1.NN line")
	}
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	cur := regexp.MustCompile(`(?m)^go (1\.\d+)`).FindSubmatch(mod)
	if cur == nil {
		t.Fatal("go.mod has no go directive")
	}
	if string(cur[1]) != string(rev[1]) {
		t.Fatalf("internal/xmlns/UPSTREAM was reviewed against Go %s; review stdlib encoding/xml fixes and update UPSTREAM (go.mod is %s)", rev[1], cur[1])
	}
}
