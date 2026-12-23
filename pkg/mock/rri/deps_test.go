//go:build unit

package rri_test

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

func TestRRILibraryGraphIsLean(t *testing.T) {
	const mod = "github.com/riftcell/epp-test/"
	var bad []string
	for _, d := range goListDeps(t, "./pkg/mock/rri/...") {
		switch {
		case d == mod+"internal/eppsim",
			strings.HasPrefix(d, mod+"pkg/epp/"),
			strings.HasPrefix(d, "github.com/gopacket/gopacket"),
			strings.HasPrefix(d, "github.com/DENICeG/go-rriclient"),
			strings.HasPrefix(d, "github.com/prometheus/"):
			bad = append(bad, d)
		}
	}
	require.Empty(t, bad, "pkg/mock/rri links a banned package")
}
