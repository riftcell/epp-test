//go:build unit

package eppsim

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/seed"
)

// The rows below prove that with every Phase 31 option unset (poll payloads, registry lock and suspend events,
// contact cleanup, pending actions) the output is what it was before: poll bytes, eurid event wording, the state
// export and the svTRID numbering. The goldens were generated from the behaviour before Phase 31.

// TestV15CompatPollReqPlain pins the bytes of poll req, ack and an empty queue for plain messages.
func TestV15CompatPollReqPlain(t *testing.T) {
	s := New(v14Cfg(t, "generic"))
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	var r v14Rec
	for _, text := range []string{"first plain message", "second plain message"} {
		msg, err := s.Enqueue("reg-a", text, "")
		require.NoError(t, err)
		fmt.Fprintf(&r.b, "-- enqueue id=%s text=%q\n", msg.ID, msg.Text)
	}
	msg, err := s.Enqueue("reg-a", "message with resData", `<x:r xmlns:x="urn:example:r"><x:v>1</x:v></x:r>`)
	require.NoError(t, err)
	fmt.Fprintf(&r.b, "-- enqueue id=%s text=%q\n", msg.ID, msg.Text)
	r.rt(t, a, "reg-a", pollFrame("req", "", "P-1"))
	r.rt(t, a, "reg-a", pollFrame("ack", "1", "P-2"))
	r.rt(t, a, "reg-a", pollFrame("req", "", "P-3"))
	r.rt(t, a, "reg-a", pollFrame("ack", "2", "P-4"))
	r.rt(t, a, "reg-a", pollFrame("req", "", "P-5"))
	r.rt(t, a, "reg-a", pollFrame("ack", "3", "P-6"))
	r.rt(t, a, "reg-a", pollFrame("req", "", "P-7"))
	v14Check(t, "v1.5.0-phase31-poll-req.golden", r.b.String())
}

const phase31EurIDSeed = `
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
`

// TestV15CompatEurIDPollEventsAll pins the eurid session with --poll-events=all for the classes that existed
// before Phase 31 (expiry, purge, status); the five new classes never fire without a lock, suspend or cleanup call.
func TestV15CompatEurIDPollEventsAll(t *testing.T) {
	cfg := v14Cfg(t, "eurid")
	cfg.ExDateMode = "expire"
	cfg.PollEvents = "all"
	sd, err := seed.Parse("p31-eurid", []byte(phase31EurIDSeed))
	require.NoError(t, err)
	cfg.Seed = sd
	s := New(cfg)
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	var r v14Rec
	require.NoError(t, s.SetServerStatus("reg-a", "example.com", "serverHold"))
	require.NoError(t, s.ClearServerStatus("reg-a", "example.com", "serverHold"))
	_, err = s.Advance(366 * 24 * time.Hour)
	require.NoError(t, err)
	r.b.WriteString("-- advance 366d\n")
	for i := 1; i <= 6; i++ {
		resp := r.rt(t, a, "reg-a", pollFrame("req", "", fmt.Sprintf("E-P%d", i)))
		m := regexp.MustCompile(`<msgQ count="\d+" id="(\d+)"`).FindStringSubmatch(resp)
		if m == nil {
			break
		}
		r.rt(t, a, "reg-a", pollFrame("ack", m[1], fmt.Sprintf("E-A%d", i)))
	}
	v14Check(t, "v1.5.0-phase31-eurid-events.golden", r.b.String())
}

const phase31StateSeed = `
contacts:
  - id: con1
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
  - name: a.example
    clID: reg-a
    registrant: con1
    authInfo: "pw-a"
  - name: b.example
    clID: reg-a
    registrant: con1
    statuses: [serverHold]
messages:
  - clID: reg-a
    msg: "seeded plain message"
  - clID: reg-a
    msg: "seeded panData message"
    panData: {name: a.example, result: true, date: "2026-01-10T00:00:00Z"}
`

// TestV15CompatStateExportNoNewKeys pins the /state export of a seeded world: none of the Phase 31 keys appear.
func TestV15CompatStateExportNoNewKeys(t *testing.T) {
	sd, err := seed.Parse("p31", []byte(phase31StateSeed))
	require.NoError(t, err)
	cfg := v14Cfg(t, "generic")
	cfg.Seed = sd
	s := New(cfg)
	st, err := s.State("")
	require.NoError(t, err)
	b, err := json.MarshalIndent(st, "", "  ")
	require.NoError(t, err)
	for _, key := range []string{"registryLock", "registryLockOwned", "suspended", "holdPreset", `"pending"`, `"ext"`, "clTRID", "svTRID"} {
		assert.NotContains(t, string(b), key)
	}
	v14Check(t, "v1.5.0-phase31-state.golden", string(b)+"\n")
}

// TestV15CompatSvTRIDSequence checks that without --pending-actions create, renew, update and transfer keep the
// plain mock-N svTRID sequence (the answers are the normal ones, no 1001), without the golden's mock-<N> masking.
func TestV15CompatSvTRIDSequence(t *testing.T) {
	cfg := v14Cfg(t, "generic")
	cfg.TransferWindow = 0
	s := New(cfg)
	addr := startServer(t, s)
	a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
	sv := regexp.MustCompile(`<svTRID>(mock-\d+)</svTRID>`)
	var got []string
	var codes []string
	step := func(_ string, resp string) {
		m := sv.FindStringSubmatch(resp)
		require.NotNil(t, m, resp)
		got = append(got, m[1])
		cm := regexp.MustCompile(`<result code="(\d+)"`).FindStringSubmatch(resp)
		require.NotNil(t, cm, resp)
		codes = append(codes, cm[1])
	}
	var r v14Rec
	step("a", r.rt(t, a, "reg-a", validContact(testRegistrant, "S-1")))
	step("a", r.rt(t, a, "reg-a", domCreatePW("example.com", "pw-ex", "S-2")))
	step("a", r.rt(t, a, "reg-a", domRenew("example.com", "2027-01-15", "1", "y", "S-3")))
	step("a", r.rt(t, a, "reg-a", domUpdate("example.com", `<domain:chg><domain:authInfo><domain:pw>pw-new</domain:pw></domain:authInfo></domain:chg>`, "S-4")))
	step("b", r.rt(t, b, "reg-b", domTransfer("example.com", "request", "pw-new", "", "", "S-5")))
	// the logins consumed the first svTRIDs, so the sequence is contiguous from the first step on.
	var n int
	_, err := fmt.Sscanf(got[0], "mock-%d", &n)
	require.NoError(t, err)
	var want []string
	for i := range got {
		want = append(want, fmt.Sprintf("mock-%d", n+i))
	}
	assert.Equal(t, want, got)
	// contact create, domain create, renew and update answer 1000 (1001 is a pending-action answer)
	assert.Equal(t, []string{"1000", "1000", "1000", "1000"}, codes[:4])
	v14Check(t, "v1.5.0-phase31-svtrid.golden", r.b.String())
}
