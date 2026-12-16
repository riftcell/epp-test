//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLifecycleConfigGraceNeedsRGP(t *testing.T) {
	_, err := NewServer(Config{Mode: ModeStateful, Grace: true})
	require.ErrorIs(t, err, ErrGraceNeedsRGP)
}

func TestLifecycleConfigBadExDateMode(t *testing.T) {
	_, err := NewServer(Config{Mode: ModeStateful, ExDateMode: "weekly"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown exdate mode")
}

func TestLifecycleConfigBadPollEvents(t *testing.T) {
	_, err := NewServer(Config{Mode: ModeStateful, PollEvents: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown poll event class")
}

func TestLifecycleConfigValid(t *testing.T) {
	s, err := NewServer(Config{Mode: ModeStateful, Grace: true, RGP: true, ExDateMode: "expire", PollEvents: "all",
		AddGrace: time.Hour, TransferLock: time.Hour, ContactTransfer: true})
	require.NoError(t, err)
	o := s.registryOptions("k")
	assert.True(t, o.Grace)
	assert.Equal(t, "expire", string(o.ExDateMode))
	assert.NotZero(t, o.PollEvents)
	assert.True(t, o.ContactTransfer)
	assert.Equal(t, time.Hour, o.AddGrace)
}

func TestLifecycleConfigStatelessIgnored(t *testing.T) {
	_, err := NewServer(Config{Mode: ModeStateless, Grace: true, ExDateMode: "weekly", PollEvents: "bogus"})
	require.NoError(t, err)
}
