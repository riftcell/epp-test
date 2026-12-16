//go:build unit

package eppsim

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestV13Compat proves unset v1.4 options give v1.3 bytes.
//
// EXTENSION RULE: every option added in Phases 21-23 (lifecycle, metrics, profile files, ...) MUST append a
// zero-value entry to v14ZeroOptions in the SAME commit that adds the option. A non-zero default changes a byte
// and fails this test. NEVER regenerate testdata/compat (the files were recorded from tag v1.3.0 code); NEVER
// run -update on the stateless golden suite.
//
// This file must compile against the v1.3.0 tree: use only symbols that exist there.
var v14ZeroOptions = []struct {
	name  string
	apply func(*Config)
}{
	{"TransferWindow=0", func(c *Config) { c.TransferWindow = 0 }},
	{"RGP=false", func(c *Config) { c.RGP = false }},
	{"PollPiggyback=false", func(c *Config) { c.PollPiggyback = false }},
	{"DeleteGrace=0", func(c *Config) { c.DeleteGrace = 0 }},
	{"Grace=false", func(c *Config) { c.Grace = false }},
	{"AddGrace=0", func(c *Config) { c.AddGrace = 0 }},
	{"RenewGrace=0", func(c *Config) { c.RenewGrace = 0 }},
	{"AutoRenewGrace=0", func(c *Config) { c.AutoRenewGrace = 0 }},
	{"TransferGrace=0", func(c *Config) { c.TransferGrace = 0 }},
	{"ExDateMode=off", func(c *Config) { c.ExDateMode = "off" }},
	{"TransferLock=0", func(c *Config) { c.TransferLock = 0 }},
	{"ContactTransfer=false", func(c *Config) { c.ContactTransfer = false }},
	{"PollEvents=empty", func(c *Config) { c.PollEvents = "" }},
}

// compatTranscript is a stateful single-connection session shared by all profiles.
func compatTranscript() []string {
	return []string{
		loginAs("reg-a", "pw", "CT-1"),
		validContact(testRegistrant, "CT-2"),
		hostCreate("ns1.compat.example", "CT-3", "192.0.2.1"),
		domCreateNS("compat.example", "CT-4", "ns1.compat.example"),
		domInfo("compat.example", "all", "", "CT-5"),
		domUpdate("compat.example", `<domain:add><domain:status s="clientHold"/></domain:add>`, "CT-6"),
		domRenew("compat.example", "2027-01-15", "1", "y", "CT-7"),
		domTransfer("compat.example", "request", "x", "", "", "CT-8"),
		pollFrame("req", "", "CT-9"),
		domDelete("compat.example", "CT-10"),
		logoutFrame("CT-11"),
	}
}

func TestV13Compat(t *testing.T) {
	for _, name := range []string{"generic", "nicat", "internetx", "eurid"} {
		t.Run(name, func(t *testing.T) {
			cfg := fixedCfg(t)
			if name != "generic" {
				cfg.RegistryProfile = name
			}
			for _, o := range v14ZeroOptions {
				o.apply(&cfg)
			}
			addr := startServer(t, New(cfg))
			got := runTranscript(t, addr, false, goldenScenario{name: name, frames: compatTranscript()})
			got = goldenSvRe.ReplaceAllString(got, "mock-<N>")
			path := filepath.Join("testdata", "compat", "v1.3.0-stateful-"+name+".golden")
			if *update {
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte(got), 0o644)) //nolint:gosec // test fixture
				return
			}
			want, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
			require.NoError(t, err)
			assert.Equal(t, goldenSvRe.ReplaceAllString(string(want), "mock-<N>"), got)
		})
	}
}

func TestV13CompatRegistryNotEmpty(t *testing.T) {
	assert.GreaterOrEqual(t, len(v14ZeroOptions), 1)
}
