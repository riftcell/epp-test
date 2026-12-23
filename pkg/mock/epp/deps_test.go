//go:build unit

package epp_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func goListDeps(t *testing.T, patterns ...string) []string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	args := append([]string{"list", "-deps", "-f", "{{.ImportPath}}"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.Fields(string(out))
}

func TestNoPrometheusInLibraryGraph(t *testing.T) {
	deps := goListDeps(t, "./pkg/mock/epp/...", "./pkg/mock/admin/...", "./pkg/mock/rri/...",
		"./internal/eppsim", "./internal/eppsim/admin", "./internal/eppsim/metrics", "./cmd/mock-rri-server")
	var bad []string
	for _, d := range deps {
		if strings.HasPrefix(d, "github.com/prometheus/") {
			bad = append(bad, d)
		}
	}
	require.Empty(t, bad, "library graph links prometheus")

	t.Run("promreg carries the registry", func(t *testing.T) {
		require.Contains(t, goListDeps(t, "./internal/eppsim/promreg"), "github.com/prometheus/client_golang/prometheus")
	})
	t.Run("mock-epp-server carries the registry", func(t *testing.T) {
		require.Contains(t, goListDeps(t, "./cmd/mock-epp-server"), "github.com/prometheus/client_golang/prometheus")
	})
}
