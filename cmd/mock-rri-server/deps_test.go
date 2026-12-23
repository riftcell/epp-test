//go:build unit

package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRRIBinaryDependencies keeps the RRI binary free of the EPP simulator, pcap code,
// the go-rriclient oracle, prometheus and nbio/xml. net/http, yaml and internal/rrisim
// are expected.
func TestRRIBinaryDependencies(t *testing.T) {
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	cmd := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "./cmd/mock-rri-server")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	var bad []string
	for _, d := range strings.Fields(string(out)) {
		switch {
		case d == "github.com/riftcell/epp-test/internal/eppsim",
			strings.HasPrefix(d, "github.com/riftcell/epp-test/pkg/epp/"),
			strings.HasPrefix(d, "github.com/gopacket/gopacket"),
			strings.HasPrefix(d, "github.com/DENICeG/go-rriclient"),
			strings.HasPrefix(d, "github.com/prometheus/"),
			strings.HasPrefix(d, "github.com/nbio/"):
			bad = append(bad, d)
		}
	}
	require.Empty(t, bad, "mock-rri-server links forbidden packages")
}
