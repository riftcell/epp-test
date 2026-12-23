//go:build unit

package eppxsd

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// TestProvenanceMatchesFiles recomputes the sha256 of every embedded file listed in PROVENANCE.
func TestProvenanceMatchesFiles(t *testing.T) {
	prov, err := schemasFS.ReadFile("schemas/PROVENANCE")
	require.NoError(t, err)
	rows := 0
	for _, line := range strings.Split(string(prov), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || len(f[0]) != 64 {
			continue
		}
		rows++
		data, err := schemasFS.ReadFile("schemas/" + f[1])
		require.NoError(t, err, f[1])
		require.Equal(t, f[0], sum(data), "%s differs from its PROVENANCE row", f[1])
	}
	require.Equal(t, 10, rows, "9 schemas plus the licence")
	for _, r := range bundleRoots {
		require.Contains(t, string(prov), "  "+r+"  ", "no PROVENANCE row for %s", r)
	}
}

// TestInternetxCopiesMatchThirdParty keeps the two extension schemas byte-equal to the vendored originals.
func TestInternetxCopiesMatchThirdParty(t *testing.T) {
	for _, n := range []string{"rfc8748_fee_extension.xsd", "ext_domainrobot.xsd"} {
		emb, err := schemasFS.ReadFile("schemas/" + n)
		require.NoError(t, err)
		orig, err := os.ReadFile("../../third_party/internetx/" + n)
		require.NoError(t, err)
		require.Equal(t, sum(orig), sum(emb), n)
	}
}
