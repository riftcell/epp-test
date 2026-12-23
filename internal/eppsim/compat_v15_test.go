//go:build unit

package eppsim

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const v15EagerSettleGolden = "v1.5.0-transfer-window-eager-settle.golden"

// TestV15CompatEagerSettleTransferWindow pins the v1.5.0 behaviour: Server.Advance settles due
// transfer auto-approvals immediately, with no follow-up command needed. The v1.4.0 row advances
// with the raw clock and stays frozen.
func TestV15CompatEagerSettleTransferWindow(t *testing.T) {
	cfg := v14Cfg(t, "generic")
	cfg.TransferWindow = 15 * time.Second
	s := New(cfg)
	addr := startServer(t, s)
	a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
	var r v14Rec
	r.rt(t, a, "reg-a", validContact(testRegistrant, "TW-1"))
	r.rt(t, a, "reg-a", domCreatePW("example.com", "pw-ex", "TW-2"))
	r.rt(t, a, "reg-a", hostCreate("ns1.example.com", "TW-3", "192.0.2.1"))
	r.rt(t, b, "reg-b", domTransfer("example.com", "request", "pw-ex", "", "", "TW-4"))

	_, err := s.Advance(15 * time.Second)
	require.NoError(t, err)
	r.b.WriteString("-- advance 15s\n")

	// No EPP command has run since Advance: the state must already show the approved transfer.
	st, err := s.State("")
	require.NoError(t, err)
	var sponsor string
	for _, d := range st.Domains {
		if d.Name == "example.com" {
			sponsor = d.ClID
		}
	}
	require.Equal(t, "reg-b", sponsor, "Advance settled the due transfer without a follow-up command")

	msg, err := s.Enqueue("reg-a", "v15 scripted message", "")
	fmt.Fprintf(&r.b, "-- enqueue err=%v text=%q\n", err, msg.Text)
	r.rt(t, b, "reg-b", domTransfer("example.com", "query", "", "", "", "TW-5"))
	r.rt(t, a, "reg-a", pollFrame("req", "", "TW-6"))
	v14Check(t, v15EagerSettleGolden, r.b.String())
}
