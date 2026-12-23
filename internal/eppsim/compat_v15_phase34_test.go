//go:build unit

package eppsim

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The rows below prove that with no verification case open and the poll format unset, the poll messages of the
// generic, nicat, eurid and internetx profiles are what they were before the poll format and verification case
// options existed: transfer request and approval, delete, suspend and expiry events, and domain info with no
// case block. The first golden was generated from the behaviour before those options; the second golden records
// the profile format for the three profiles that define one.

// p34Scenario runs one session per profile and records every frame. PollEvents is set to all so that the
// server-initiated classes are queued; the poll format comes from the config passed in.
func p34Scenario(t *testing.T, profiles []string, mod func(*Config)) string {
	t.Helper()
	var r v14Rec
	for _, profile := range profiles {
		cfg := p33Cfg(t, profile)
		cfg.TransferWindow = time.Hour
		cfg.PollEvents = "all"
		mod(&cfg)
		s := New(cfg)
		addr := startServer(t, s)
		a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "PF-1"))
		r.rt(t, b, "reg-b", domTransfer("example.com", "request", "pw-ex", "", "", "PF-2"))
		r.rt(t, a, "reg-a", domTransfer("example.com", "approve", "", "", "", "PF-3"))
		r.rt(t, a, "reg-a", domDelete("other.com", "PF-4"))
		require.NoError(t, s.SuspendDomain("reg-b", "example.com"))
		_, err := s.Advance(40 * 24 * time.Hour)
		require.NoError(t, err)
		r.b.WriteString("-- advance 40d\n")
		for i := 1; i <= 8; i++ {
			pa := r.rt(t, a, "reg-a", pollFrame("req", "", fmt.Sprintf("PF-A%d", i)))
			pb := r.rt(t, b, "reg-b", pollFrame("req", "", fmt.Sprintf("PF-B%d", i)))
			if cfg.PollFormat != "profile" {
				assert.NotContains(t, pa+pb, "foa3Notify", profile)
			}
			r.rt(t, a, "reg-a", pollFrame("ack", fmt.Sprintf("%d", i), fmt.Sprintf("PF-AA%d", i)))
			r.rt(t, b, "reg-b", pollFrame("ack", fmt.Sprintf("%d", i), fmt.Sprintf("PF-BA%d", i)))
		}
	}
	return r.b.String()
}

// TestV15CompatPollFormatUnset pins the poll output of all profiles with the poll format unset and no case
// open, and checks that an explicit generic format gives the same bytes.
func TestV15CompatPollFormatUnset(t *testing.T) {
	got := p34Scenario(t, v14Profiles, func(*Config) {})
	v14Check(t, "v1.5.0-phase34-poll-format-unset.golden", got)
}

//p34-profile-start

// TestV15CompatPollFormatGenericExplicit checks that naming the generic format changes nothing.
func TestV15CompatPollFormatGenericExplicit(t *testing.T) {
	unset := p34Scenario(t, v14Profiles, func(*Config) {})
	explicit := p34Scenario(t, v14Profiles, func(c *Config) { c.PollFormat = "generic" })
	assert.Equal(t, goldenSvRe.ReplaceAllString(unset, "mock-<N>"), goldenSvRe.ReplaceAllString(explicit, "mock-<N>"))
}

// TestV15CompatPollFormatProfile records the profile format for the profiles that define one.
func TestV15CompatPollFormatProfile(t *testing.T) {
	got := p34Scenario(t, []string{"nicat", "eurid", "internetx"}, func(c *Config) { c.PollFormat = "profile" })
	v14Check(t, "v1.5.0-phase34-poll-format-profile.golden", got)
}
