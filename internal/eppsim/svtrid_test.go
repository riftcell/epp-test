//go:build unit

package eppsim

import (
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

var svTRIDRe = regexp.MustCompile(`<svTRID>(mock-\d+)</svTRID>`)

func TestSvTRIDUniqueConcurrent(t *testing.T) {
	const conns, perConn = 50, 20
	p := fault.FaultProfile{FaultMismatch: "domain:create"}
	require.NoError(t, p.ParseDurations())
	addr := startServer(t, New(Config{Profile: p, Limits: Limits{MaxCheckNames: 2}}))

	names := func(n int) string {
		var sb strings.Builder
		for i := 0; i < n; i++ {
			sb.WriteString(`<domain:name>n` + string(rune('a'+i)) + `.example</domain:name>`)
		}
		return sb.String()
	}
	frames := []string{
		domainInfo("C-1"),
		"hello world",
		eppCmd(`<foo/>`, "C-3"),
		loginAs("u", "p", "C-4"),
		objCmd("domain", "create", objBody("domain", "create"), "C-5"),
		objCmd("domain", "check", names(3), "C-6"),
		objCmd("domain", "check", names(1), "C-7"),
		eppCmd(`<poll op="req"/>`, "C-8"),
		loginAs("u", "p", "C-9"),
	}

	var (
		mu   sync.Mutex
		seen = map[string]int{}
		wg   sync.WaitGroup
	)
	for g := 0; g < conns; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := net.Dial("tcp", addr)
			if err != nil {
				t.Errorf("dial: %v", err)
				return
			}
			defer func() { _ = c.Close() }() //nolint:errcheck // test teardown
			if err := c.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
				t.Errorf("deadline: %v", err)
				return
			}
			if _, err := frame.ReadFrame(c); err != nil {
				t.Errorf("greeting: %v", err)
				return
			}
			for i := 0; i < perConn; i++ {
				if err := frame.WriteFrame(c, []byte(frames[i%len(frames)])); err != nil {
					t.Errorf("write: %v", err)
					return
				}
				b, err := frame.ReadFrame(c)
				if err != nil {
					t.Errorf("read frame %d: %v", i, err)
					return
				}
				m := svTRIDRe.FindAllStringSubmatch(string(b), -1)
				if len(m) != 1 {
					t.Errorf("frame %d: want exactly one svTRID, got %d in %s", i, len(m), b)
					return
				}
				mu.Lock()
				seen[m[0][1]]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	assert.Len(t, seen, conns*perConn)
	for id, n := range seen {
		assert.Equal(t, 1, n, "duplicate svTRID %s", id)
	}
}
