//go:build unit

package eppsim

import (
	"fmt"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestV15CompatPhase37SchemaFixes records the corrected bytes: the greeting with its dcp element and the extValue
// value with an element child, in a stateful session (generic profile).
func TestV15CompatPhase37SchemaFixes(t *testing.T) {
	s := New(v14Cfg(t, "generic"))
	addr := startServer(t, s)
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	g := sweepRead(t, c)
	var r v14Rec
	fmt.Fprintf(&r.b, "<< %s\n", goldenTimeRe.ReplaceAllString(string(g), "<TIME>"))
	r.rt(t, c, "reg-a", loginAs("reg-a", "pw", "P37-1"))
	r.rt(t, c, "reg-a", domInfo("missing.example", "", "", "P37-2")) // 2303 with extValue
	r.rt(t, c, "reg-a", hostInfo("ns9.example.com", "P37-3"))        // 2303
	r.rt(t, c, "reg-a", logoutFrame("P37-4"))
	v14Check(t, "v1.5.0-phase37-schema-fixes.golden", r.b.String())
}
