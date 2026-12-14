//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

// goldenServer starts a fresh Server (svTRID counter at 0) on 127.0.0.1:0 for one
// scenario and returns its address. maxFrame <= 0 means frame.DefaultMaxFrame.
func goldenServer(t *testing.T, p fault.FaultProfile, maxFrame int) string {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	return startServer(t, New(Config{Profile: p, MaxFrame: maxFrame, Mode: ModeStateless}))
}
