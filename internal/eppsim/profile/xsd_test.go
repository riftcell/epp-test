//go:build unit

package profile

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	feeXSD       = "../../../third_party/internetx/rfc8748_fee_extension.xsd"
	domainrobotX = "../../../third_party/internetx/ext_domainrobot.xsd"
)

// requireXmllint returns the xmllint path; it skips locally when absent and fails in CI.
func requireXmllint(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("xmllint")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatal("xmllint is required in CI (install libxml2-utils)")
		}
		t.Skip("xmllint not installed")
	}
	return p
}

// validateXSD validates doc against the schema file xsd with xmllint.
func validateXSD(t *testing.T, xsd string, doc []byte) {
	t.Helper()
	bin := requireXmllint(t)
	f := filepath.Join(t.TempDir(), "doc.xml")
	require.NoError(t, os.WriteFile(f, doc, 0o600))
	out, err := exec.Command(bin, "--noout", "--schema", xsd, f).CombinedOutput() //nolint:gosec // fixed binary, temp file path
	require.NoError(t, err, "xsd validation failed:\n%s\n%s", out, doc)
}
