//go:build unit

package main

import (
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

func loadFlags(t *testing.T, args ...string) (fault.FaultProfile, error) {
	t.Helper()
	return loadFaultProfileFromArgs(t, args)
}

func TestInlineFaultYAML(t *testing.T) {
	p, err := loadFlags(t, "-fault-profile-yaml", "disconnect_at: pre-greeting")
	require.NoError(t, err)
	assert.Equal(t, "pre-greeting", p.DisconnectAt)

	enc := base64.StdEncoding.EncodeToString([]byte("disconnect_at: post-greeting"))
	p, err = loadFlags(t, "-fault-profile-yaml", enc)
	require.NoError(t, err)
	assert.Equal(t, "post-greeting", p.DisconnectAt)
}

func TestInlineFaultFlagOverrides(t *testing.T) {
	p, err := loadFlags(t, "-fault-profile-yaml", "response_delay: 2s", "-response-delay=1s")
	require.NoError(t, err)
	assert.Equal(t, "1s", p.ResponseDelay)
}

func TestInlineFaultErrors(t *testing.T) {
	_, err := loadFlags(t, "-fault-profile-yaml", "bogus_key: 1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bogus_key")

	_, err = loadFlags(t, "-fault-profile-yaml", "response_delay: 1s", "-fault-profile", "x.yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mutually exclusive")
}

func TestSplitWritesAndDelayRange(t *testing.T) {
	p, err := loadFlags(t, "-split-writes=5,10ms", "-response-delay=50ms-500ms")
	require.NoError(t, err)
	assert.Equal(t, "5,10ms", p.SplitWrites)
	assert.True(t, p.HasDelayRange())

	_, err = loadFlags(t, "-split-writes=abc")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "split_writes")

	_, err = loadFlags(t, "-response-delay=garbage")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "response_delay")

	p, err = loadFlags(t, "-response-delay=100ms")
	require.NoError(t, err)
	assert.False(t, p.HasDelayRange())
}

func TestRunMutuallyExclusiveInline(t *testing.T) {
	assert.Equal(t, 2, run([]string{"-seed", "a.yaml", "-seed-yaml", "contacts: []"}))
	assert.Equal(t, 2, run([]string{"-fault-profile", "a.yaml", "-fault-profile-yaml", "response_delay: 1s"}))
	assert.Equal(t, 2, run([]string{"-split-writes=abc"}))
	assert.Equal(t, 2, run([]string{"-seed-yaml", "!!!"}))
	assert.Equal(t, 2, run([]string{"-fault-profile-yaml", "response_delay: garbage"}))
}

// TestRunFaultErrorsKeepV14ExitCode pins exit 1 for fault errors that existed in v1.4.
func TestRunFaultErrorsKeepV14ExitCode(t *testing.T) {
	assert.Equal(t, 1, run([]string{"-response-delay=garbage"}))
	assert.Equal(t, 1, run([]string{"-malformed-frame=bogus"}))
	assert.Equal(t, 1, run([]string{"-fault-profile", filepath.Join(t.TempDir(), "missing.yaml")}))
}

func TestProxyConflictsInline(t *testing.T) {
	base := proxyFlags{Upstream: "h:1", Record: "r", Addr: "127.0.0.1:0"}
	for name, f := range map[string]proxyFlags{
		"fault-profile-yaml": {FaultProfileYAML: "x: 1"},
		"seed-yaml":          {SeedYAML: "x: 1"},
		"split-writes":       {SplitWrites: "5"},
	} {
		pf := base
		pf.FaultProfileYAML, pf.SeedYAML, pf.SplitWrites = f.FaultProfileYAML, f.SeedYAML, f.SplitWrites
		err := validateProxy(pf)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "--"+name)
	}
}
