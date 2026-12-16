//go:build unit

package conformance_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
	"github.com/riftcell/epp-test/pkg/runner"
)

// denicStub models a DENIC-style registrar: it satisfies registrar.Registrar but neither SecDNSManager nor
// RGPRestorer. The embedded nil interface is never called: unsupported steps fail before reaching the registrar.
type denicStub struct{ registrar.Registrar }

func (denicStub) Name() string { return "denic" }

// recordingTB captures runner failures instead of failing the real test.
type recordingTB struct {
	testing.TB
	mu     sync.Mutex
	errors []string
}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

const unsupportedSteps = `
name: %s
steps:
  - name: sec
    op: secdns_domain
    params: {name: a.example, rem_all: true}
%s
  - name: restore
    op: restore_domain
    params: {name: a.example, op: request}
%s
  - name: create
    op: create_domain
    params:
      name: a.example
      secdns:
        ds: [{key_tag: 1, alg: 13, digest_type: 1, digest: "49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC"}]
%s
`

func writeUnsupportedScenario(t *testing.T, name string, expect string) string {
	t.Helper()
	block := ""
	if expect != "" {
		block = "    expect: {" + expect + "}"
	}
	path := filepath.Join(t.TempDir(), name+".yaml")
	require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(unsupportedSteps, name, block, block, block)), 0o600))
	return path
}

// TestUnsupportedDENICStyle: a registrar without the optional interfaces reports secdns_domain, restore_domain and
// create_domain+secdns as unsupported, and expect.unsupported tolerates it (CLNT-04).
func TestUnsupportedDENICStyle(t *testing.T) {
	path := writeUnsupportedScenario(t, "unsupported_tolerated", "unsupported: true")
	rec := &recordingTB{TB: t}
	runner.RunScenarioWithOptions(rec, path, denicStub{}, runner.Options{ResultName: "unsupported_tolerated (stub)"})
	assert.Empty(t, rec.errors)
}

// TestUnsupportedWithoutExpectFails: without expect.unsupported the first unsupported step fails the scenario
// (the runner stops at the first failure), naming the missing expectation.
func TestUnsupportedWithoutExpectFails(t *testing.T) {
	path := writeUnsupportedScenario(t, "unsupported_negative", "")
	rec := &recordingTB{TB: t}
	runner.RunScenarioWithOptions(rec, path, denicStub{}, runner.Options{ResultName: "unsupported_negative (stub)"})
	require.Len(t, rec.errors, 1)
	assert.Contains(t, rec.errors[0], "unsupported: true")

	// Keep the deliberately failed result out of the shared report written by TestMain.
	for _, r := range runner.Flush() {
		if !strings.HasPrefix(r.Name, "unsupported_negative") {
			runner.Append(r)
		}
	}
}
