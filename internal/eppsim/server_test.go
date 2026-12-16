//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewServerReplayStrictNeedsReplay(t *testing.T) {
	_, err := NewServer(Config{ReplayStrict: true})
	require.ErrorIs(t, err, ErrReplayStrictNoReplay)
}

func TestDefaultTransferWindowValue(t *testing.T) {
	assert.Equal(t, 15*time.Second, DefaultTransferWindow)
}
