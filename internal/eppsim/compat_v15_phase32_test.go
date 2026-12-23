//go:build unit

package eppsim

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/seed"
)

// The rows below prove that with the quarantine option unset the output is what it was before Phase 32:
// eurid delete is immediate, expiry under exdate mode expire purges at exDate, eurid frames without a
// domain-ext extension produce the same bytes, the greeting is unchanged and the other profiles answer
// domain:info as before. The goldens were generated from the behaviour before Phase 32.

const phase32Seed = `
contacts:
  - id: regc1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max Mustermann
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: example.com
    clID: reg-a
    registrant: regc1
    authInfo: pw-ex
    exDate: "+30d"
  - name: other.com
    clID: reg-a
    registrant: regc1
    authInfo: pw-ot
    exDate: "+30d"
`

func phase32Cfg(t *testing.T, profile string) Config {
	t.Helper()
	cfg := v14Cfg(t, profile)
	sd, err := seed.Parse("p32", []byte(phase32Seed))
	require.NoError(t, err)
	cfg.Seed = sd
	return cfg
}

// TestV15CompatEurIDDeleteImmediate pins the greeting and a delete session with quarantine unset: the delete
// answers 1000 and the name is gone at once; a renew, a transfer and an info without domain-ext are unchanged.
func TestV15CompatEurIDDeleteImmediate(t *testing.T) {
	s := New(phase32Cfg(t, "eurid"))
	addr := startServer(t, s)
	var r v14Rec
	r.b.WriteString("-- greeting\n" + dialServerRaw(t, addr) + "\n")
	a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
	r.rt(t, a, "reg-a", domInfo("example.com", "", "", "N-1"))
	r.rt(t, a, "reg-a", domRenew("example.com", "2026-01-31", "1", "y", "N-2"))
	r.rt(t, b, "reg-b", domTransfer("other.com", "request", "pw-ot", "", "", "N-3"))
	r.rt(t, a, "reg-a", domDelete("example.com", "N-4"))
	r.rt(t, a, "reg-a", domInfo("example.com", "", "", "N-5"))
	r.rt(t, a, "reg-a", domCheck("example.com", "N-6"))
	r.rt(t, a, "reg-a", pollFrame("req", "", "N-7"))
	v14Check(t, "v1.5.0-phase32-eurid-delete.golden", r.b.String())
}

// TestV15CompatEurIDExpiryPurges pins expiry under exdate mode expire with quarantine unset: the domain is
// purged at exDate, with the pre-existing poll classes only.
func TestV15CompatEurIDExpiryPurges(t *testing.T) {
	cfg := phase32Cfg(t, "eurid")
	cfg.ExDateMode = "expire"
	cfg.PollEvents = "all"
	s := New(cfg)
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	var r v14Rec
	_, err := s.Advance(31 * 24 * time.Hour)
	require.NoError(t, err)
	r.b.WriteString("-- advance 31d\n")
	r.rt(t, a, "reg-a", domInfo("example.com", "", "", "X-1"))
	for i := 1; i <= 4; i++ {
		r.rt(t, a, "reg-a", pollFrame("req", "", fmt.Sprintf("X-P%d", i)))
		r.rt(t, a, "reg-a", pollFrame("ack", fmt.Sprintf("%d", i), fmt.Sprintf("X-A%d", i)))
	}
	v14Check(t, "v1.5.0-phase32-eurid-expiry.golden", r.b.String())
}

// TestV15CompatInfoOtherProfiles pins domain:info for the generic, nicat and internetx profiles.
func TestV15CompatInfoOtherProfiles(t *testing.T) {
	var r v14Rec
	for _, profile := range []string{"generic", "nicat", "internetx"} {
		s := New(phase32Cfg(t, profile))
		addr := startServer(t, s)
		a := connAs(t, addr, "reg-a")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "O-1"))
		r.rt(t, a, "reg-a", domDelete("other.com", "O-2"))
		r.rt(t, a, "reg-a", domInfo("other.com", "", "", "O-3"))
	}
	v14Check(t, "v1.5.0-phase32-info-profiles.golden", r.b.String())
}
