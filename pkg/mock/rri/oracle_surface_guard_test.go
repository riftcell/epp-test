//go:build unit

package rri_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var actionDecl = regexp.MustCompile(`Action[A-Za-z0-9]+\s+QueryAction\s*=\s*"([A-Z0-9-]+)"`)

// TestSurfaceCoversAllActions fails when go-rriclient's query.go declares an action that the full-surface table
// has no success and failure case for. It runs the surface itself so it does not depend on test order.
func TestSurfaceCoversAllActions(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/DENICeG/go-rriclient").Output()
	require.NoError(t, err)
	src, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "pkg", "rri", "query.go"))
	require.NoError(t, err)

	var actions []string
	for _, m := range actionDecl.FindAllStringSubmatch(string(src), -1) {
		actions = append(actions, m[1])
	}
	sort.Strings(actions)
	require.GreaterOrEqual(t, len(actions), 15, "action regexp matched too few declarations: %v", actions)

	covered := runSurface(t)
	for _, a := range actions {
		assert.True(t, covered[a+":ok"] && covered[a+":fail"],
			"go-rriclient action %s has no stateful RRI conformance coverage; add it to oracle_surface_test.go", a)
	}
}
