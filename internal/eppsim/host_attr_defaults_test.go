//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const attrOnlyNS = `<domain:ns><domain:hostAttr><domain:hostName>ns1.other.net</domain:hostName></domain:hostAttr>` +
	`<domain:hostAttr><domain:hostName>ns2.other.net</domain:hostName></domain:hostAttr></domain:ns>`

// attrCode creates a domain with hostAttr nameservers against cfg and returns the response.
func attrCode(t *testing.T, cfg Config) string {
	t.Helper()
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	ensureRegistrant(t, c)
	return roundTrip(t, c, attrCreate("attr.example", attrOnlyNS, "HA-1"))
}

func TestHostAttrLifecycleDefaultsPerProfile(t *testing.T) {
	for name, want := range map[string]string{"nicat": `code="1000"`, "internetx": `code="1000"`, "eurid": ""} {
		cfg := ldCfg(t, name)
		s, err := NewServer(cfg)
		require.NoError(t, err, name)
		assert.Equal(t, name != "eurid", s.cfg.HostAttr, name)
		if name != "eurid" {
			assert.Equal(t, "lifecycle-defaults:"+name, srcOf(s, "host-attr").Source, name)
		} else {
			assert.Equal(t, "default", srcOf(s, "host-attr").Source, name)
		}
		if name == "eurid" { // eurid contacts need the contact-ext type, so the wire check is the config switch above
			continue
		}
		assert.Contains(t, attrCode(t, cfg), want, name)
	}
}

func TestHostAttrNoSwitchAnswers2102(t *testing.T) {
	for _, name := range []string{"generic", "nicat", "internetx"} {
		cfg := fixedCfg(t)
		cfg.RegistryProfile = name
		assert.Contains(t, attrCode(t, cfg), `code="2102"`, name)
	}
}

func TestHostAttrExplicitAndFileKey(t *testing.T) {
	cfg := ldCfg(t, "nicat")
	cfg.Explicit.HostAttr = true // explicit false beats the profile default
	cfg.ExplicitSource = map[string]string{"host-attr": "flag"}
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.False(t, s.cfg.HostAttr)
	assert.Equal(t, "flag", srcOf(s, "host-attr").Source)

	cfg = fixedCfg(t)
	cfg.UserProfile = userProf(t, "name: acme\ndefaults:\n  host_attr: true\n  restore_mode: request\n")
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.True(t, s.cfg.HostAttr)
	assert.Equal(t, "request", s.cfg.RestoreMode)
}

func TestRestoreModeValidation(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.RestoreMode = "garbage"
	_, err := NewServer(cfg)
	require.ErrorContains(t, err, "restore mode")

	_, err = NewServer(func() Config {
		c := fixedCfg(t)
		c.RestoreMode = "request"
		return c
	}())
	require.NoError(t, err)
}

func TestRestoreModeSourcesAndPrecedence(t *testing.T) {
	cfg := ldCfg(t, "nicat")
	s, err := NewServer(cfg)
	require.NoError(t, err)
	got := srcOf(s, "restore-mode")
	assert.Equal(t, "report", got.Value)
	assert.Equal(t, "default", got.Source)

	cfg = ldCfg(t, "nicat")
	cfg.RestoreMode = "request"
	cfg.Explicit.RestoreMode = true
	cfg.ExplicitSource = map[string]string{"restore-mode": "env"}
	s, err = NewServer(cfg)
	require.NoError(t, err)
	got = srcOf(s, "restore-mode")
	assert.Equal(t, "request", got.Value)
	assert.Equal(t, "env", got.Source)
}

func TestHostAttrRestoreModeNotInActiveSet(t *testing.T) {
	for _, name := range []string{"nicat", "internetx", "eurid"} {
		s, err := NewServer(ldCfg(t, name))
		require.NoError(t, err)
		set := s.prof.LifecycleSet()
		require.NotNil(t, set)
		assert.NotContains(t, set.Active(), "host-attr", name)
		assert.NotContains(t, set.Active(), "restore-mode", name)
	}
}
