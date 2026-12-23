//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestPollFormatValidation(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.PollFormat = "bogus"
	_, err := NewServer(cfg)
	require.ErrorContains(t, err, "poll format")

	for _, v := range []string{"", "generic", "profile"} {
		c := fixedCfg(t)
		c.PollFormat = v
		_, err := NewServer(c)
		require.NoError(t, err, v)
	}
}

func TestPollFormatSourcesAndPrecedence(t *testing.T) {
	s, err := NewServer(ldCfg(t, "nicat"))
	require.NoError(t, err)
	got := srcOf(s, "poll-format")
	assert.Equal(t, "profile", got.Value)
	assert.Equal(t, "lifecycle-defaults:nicat", got.Source)
	assert.NotNil(t, s.registryOptions("k").PollFormatter)

	cfg := fixedCfg(t)
	cfg.UserProfile = userProf(t, "name: acme\ndefaults:\n  poll_format: profile\n")
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, "profile", s.cfg.PollFormat)

	cfg = ldCfg(t, "generic")
	cfg.UserProfile = userProf(t, "name: acme\ndefaults:\n  poll_format: profile\n")
	cfg.PollFormat = "generic"
	cfg.Explicit.PollFormat = true
	cfg.ExplicitSource = map[string]string{"poll-format": "flag"}
	s, err = NewServer(cfg)
	require.NoError(t, err)
	got = srcOf(s, "poll-format")
	assert.Equal(t, "generic", got.Value)
	assert.Equal(t, "flag", got.Source)
}

func TestPollFormatRegistryOptions(t *testing.T) {
	cfg := fixedCfg(t)
	s, err := NewServer(cfg)
	require.NoError(t, err)
	o := s.registryOptions("k")
	assert.Equal(t, store.PollFormatGeneric, o.PollFormat)
	assert.Nil(t, o.PollFormatter)

	cfg = fixedCfg(t)
	cfg.PollFormat = "profile"
	s, err = NewServer(cfg)
	require.NoError(t, err)
	assert.Equal(t, store.PollFormatProfile, s.registryOptions("k").PollFormat)
}
