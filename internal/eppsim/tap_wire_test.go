//go:build unit

package eppsim

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

var trIDRe = regexp.MustCompile(`<(clTRID|svTRID)>[^<]*</`)

var pwRe = regexp.MustCompile(`<(\w+):pw>[^<]*</`)

// normTR drops trIDs and maps the ids and authInfo the strict redactor pseudonymises.
func normTR(s string) string {
	s = trIDRe.ReplaceAllString(s, "<$1></")
	s = pwRe.ReplaceAllString(s, "<$1:pw></")
	return strings.NewReplacer("regc1", "c-1", "reg-a", "r-1").Replace(s)
}

func tapServer(t *testing.T, cfg Config) (*Server, *record.Writer, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	w, err := record.NewWriter(buf, record.Options{Source: record.SourceMockTap, Started: cfg.ClockStart})
	require.NoError(t, err)
	cfg.Record = w
	return New(cfg), w, buf
}

// finishTap waits until n exchanges are recorded (the server records after it writes the response), then finishes.
func finishTap(t *testing.T, w *record.Writer, buf *bytes.Buffer, n int) *record.Recording {
	t.Helper()
	require.Eventually(t, func() bool { return w.Stats().Recorded >= n }, 2*time.Second, 5*time.Millisecond)
	require.NoError(t, w.Finish())
	rec, err := record.Parse("tap", buf.Bytes())
	require.NoError(t, err)
	return rec
}

func TestSelfTapCanary(t *testing.T) {
	s, w, buf := tapServer(t, fixedCfg(t))
	c := dialServer(t, startServer(t, s))
	require.Contains(t, roundTrip(t, c, loginAs("reg-a", "CANARY-SELF-PW-1", "L-1")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, validContact("canc1", "C-1")), `code="1000"`)
	roundTrip(t, c, contactInfo("canc1", "s3cret-pw", "C-2"))
	roundTrip(t, c, domCreatePW("canary.example", "CANARY-AUTH-9", "D-1"))
	roundTrip(t, c, domInfo("canary.example", "", "CANARY-AUTH-9", "D-2"))
	roundTrip(t, c, pollFrame("req", "", "P-1"))
	// guard-rejected and malformed frames are not stored
	roundTrip(t, c, `<?xml version="1.0"?><!DOCTYPE epp [<!ENTITY x "y">]><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>`)
	roundTrip(t, c, `<not-xml`)
	roundTrip(t, c, logoutFrame("O-1"))
	_ = c.Close()

	rec := finishTap(t, w, buf, 5)
	require.Len(t, rec.Exchanges, 5)
	cmds := make([]string, 0, 5)
	for _, ex := range rec.Exchanges {
		cmds = append(cmds, ex.Command)
	}
	assert.Equal(t, []string{"contact:create", "contact:info", "domain:create", "domain:info", "poll"}, cmds)
	assert.Equal(t, 1, w.Stats().DroppedLogin)
	out := buf.String()
	for _, canary := range []string{"CANARY-SELF-PW-1", "CANARY-AUTH-9", "s3cret-pw", "Jane Doe", "jane@example.com"} {
		assert.NotContains(t, out, canary)
	}
	assert.Equal(t, record.SourceMockTap, rec.Source)
	assert.NotEmpty(t, rec.ExtURIs)
}

func TestSelfTapConcurrentSeq(t *testing.T) {
	s, w, buf := tapServer(t, wireCfg(t))
	addr := startServer(t, s)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := connAs(t, addr, "reg-a")
			for j := 0; j < 5; j++ {
				roundTrip(t, c, domInfo("seeded.example", "", "", "I"))
			}
		}()
	}
	wg.Wait()
	rec := finishTap(t, w, buf, 10)
	require.Len(t, rec.Exchanges, 10)
	for i, ex := range rec.Exchanges {
		assert.Equal(t, i+1, ex.Seq)
	}
}

func TestSelfTapOffUnchanged(t *testing.T) {
	c := loggedInConn(t, startServer(t, New(fixedCfg(t))))
	assert.Contains(t, roundTrip(t, c, domCheck("x.example", "K-1")), `code="1000"`)
}

func TestSelfTapRoundTrip(t *testing.T) {
	cfg := wireCfg(t)
	s, w, buf := tapServer(t, cfg)
	c := connAs(t, startServer(t, s), "reg-a")
	flow := []string{
		domInfo("seeded.example", "", "", "F-1"),
		domInfo("seeded.example", "", "", "F-2"),
		domCheck("seeded.example", "F-3"),
		domCheck("other.example", "F-4"),
	}
	want := make([]string, len(flow))
	for i, req := range flow {
		want[i] = normTR(roundTrip(t, c, req))
	}
	rec := finishTap(t, w, buf, len(flow))
	require.Len(t, rec.Exchanges, len(flow))

	rcfg := Config{Mode: ModeStateless, ClockStart: cfg.ClockStart, Replay: rec, ReplaySource: "tap", ReplayStrict: true}
	rc := dialServer(t, startServer(t, New(rcfg)))
	for i, req := range flow {
		got := normTR(roundTrip(t, rc, req))
		assert.Equal(t, want[i], got, "flow step %d", i)
	}
	miss := roundTrip(t, rc, domInfo("missing.example", "", "", "F-9"))
	assert.Contains(t, miss, `code="2400"`)
	assert.False(t, strings.Contains(miss, "code=\"1000\""))
}
