//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestV15CompatLifecycleDefaultsOffUnchanged pins that without the switch no lifecycle value is applied
// from the built-in sets, no source log exists and notes carry no lifecycle-defaults text.
func TestV15CompatLifecycleDefaultsOffUnchanged(t *testing.T) {
	for _, name := range []string{"generic", "nicat", "internetx", "eurid"} {
		t.Run(name, func(t *testing.T) {
			cfg := fixedCfg(t)
			cfg.Mode = ModeStateful
			cfg.RegistryProfile = name
			s, err := NewServer(cfg)
			require.NoError(t, err)
			for _, n := range s.ProfileNotes() {
				assert.NotContains(t, n, "lifecycle-defaults")
			}
			assert.Nil(t, s.LifecycleSources())
			assert.False(t, s.cfg.Grace)
			assert.False(t, s.cfg.RGP)
			assert.Zero(t, s.cfg.AddGrace)
			assert.Zero(t, s.cfg.TransferLock)
			assert.Zero(t, s.cfg.TransferWindow)
			assert.Empty(t, s.cfg.ExDateMode)
		})
	}
}

// TestV15CompatUserFileNotesUnchanged pins the v1.4 note strings for a profile file.
func TestV15CompatUserFileNotesUnchanged(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, fullDefaultsYAML)
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"profile=acme: set grace=true (profile default)",
		"profile=acme: set exdate-mode=autorenew (profile default)",
		"profile=acme: set transfer-lock=1440h0m0s (profile default)",
		"profile=acme: set contact-transfer=true (profile default)",
		"profile=acme: set rgp=true (profile default)",
	}, s.ProfileNotes())
	assert.Nil(t, s.LifecycleSources())
}
