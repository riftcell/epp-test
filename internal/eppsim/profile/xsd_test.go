//go:build unit

package profile

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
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

// TestDomainrobotTransferXSD cross-checks the documents the internetx transfer hook accepts (and one it refuses)
// against the vendored ext_domainrobot.xsd.
func TestDomainrobotTransferXSD(t *testing.T) {
	const hdr = `<?xml version="1.0" encoding="UTF-8"?>`
	good := hdr + `<domainrobot:domaintransfer xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0" xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">` +
		`<domainrobot:ns><domain:hostObj>ns1.other.net</domain:hostObj><domain:hostObj>ns2.other.net</domain:hostObj></domainrobot:ns>` +
		`<domainrobot:registrant>rb-con1</domainrobot:registrant><domainrobot:contact type="tech">rb-con2</domainrobot:contact>` +
		`<domainrobot:nsEntry>ns9.other.net</domainrobot:nsEntry></domainrobot:domaintransfer>`
	validateXSD(t, domainrobotX, []byte(good))
	nack := func(v string) []byte {
		return []byte(hdr + `<domainrobot:domain xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:nackReason>` + v + `</domainrobot:nackReason></domainrobot:domain>`)
	}
	validateXSD(t, domainrobotX, nack("3"))

	// The negative document: xmllint refuses nackReason 7 and so does the Go check.
	bin := requireXmllint(t)
	f := filepath.Join(t.TempDir(), "bad.xml")
	require.NoError(t, os.WriteFile(f, nack("7"), 0o600))
	require.Error(t, exec.Command(bin, "--noout", "--schema", domainrobotX, f).Run()) //nolint:gosec // fixed binary, temp file path

	p, env := inxProfile(t)
	frame := []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><transfer op="reject"/><extension>` +
		`<domainrobot:domain xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:nackReason>7</domainrobot:nackReason></domainrobot:domain></extension></command></epp>`)
	_, rej := p.PreDomainTransfer(env, "reject", frame)
	require.NotNil(t, rej)
	require.Equal(t, result.CodeParamSyntax, rej.Code)
}

// assertXSDInvalid fails the test when xmllint accepts doc against xsd.
func assertXSDInvalid(t *testing.T, xsd string, doc []byte) {
	t.Helper()
	bin := requireXmllint(t)
	f := filepath.Join(t.TempDir(), "bad.xml")
	require.NoError(t, os.WriteFile(f, doc, 0o600))
	require.Error(t, exec.Command(bin, "--noout", "--schema", xsd, f).Run(), "document should be invalid:\n%s", doc) //nolint:gosec // fixed binary, temp file path
}

// TestDomainrobotPollNotifyXSD checks the foa3Notify and job poll extensions against the vendored schema.
func TestDomainrobotPollNotifyXSD(t *testing.T) {
	const ns = `xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"`
	validateXSD(t, domainrobotX, []byte(`<domainrobot:foa3Notify `+ns+`><domainrobot:domain>a.de</domainrobot:domain><domainrobot:transferStart>2026-01-01T00:00:00Z</domainrobot:transferStart></domainrobot:foa3Notify>`))
	assertXSDInvalid(t, domainrobotX, []byte(`<domainrobot:foa3Notify `+ns+`><domainrobot:transferStart>yesterday</domainrobot:transferStart></domainrobot:foa3Notify>`))
	validateXSD(t, domainrobotX, []byte(`<domainrobot:job `+ns+`><domainrobot:svTRID>EVT-1</domainrobot:svTRID></domainrobot:job>`))
	assertXSDInvalid(t, domainrobotX, []byte(`<domainrobot:job `+ns+`/>`))
}
