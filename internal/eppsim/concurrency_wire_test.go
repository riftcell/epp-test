//go:build unit

package eppsim

import (
	"fmt"
	"math/rand/v2"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

var resultCodeRe = regexp.MustCompile(`<result code="(\d+)"`)

// sendFrame is the goroutine-safe request/response exchange (roundTrip uses require, which must not run off the test goroutine).
func sendFrame(t *testing.T, c net.Conn, req string) string {
	t.Helper()
	if err := c.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Errorf("deadline: %v", err)
		return ""
	}
	if err := frame.WriteFrame(c, []byte(req)); err != nil {
		t.Errorf("write: %v", err)
		return ""
	}
	b, err := frame.ReadFrame(c)
	if err != nil {
		t.Errorf("read: %v", err)
		return ""
	}
	return string(b)
}

func codeOf(resp string) string {
	if m := resultCodeRe.FindStringSubmatch(resp); m != nil {
		return m[1]
	}
	return ""
}

func TestConcurrentRenewWire(t *testing.T) {
	s := New(fixedCfg(t))
	addr := startServer(t, s)
	setup := connAs(t, addr, "reg-a")
	ensureRegistrant(t, setup)
	require.Contains(t, roundTrip(t, setup, domCreate("race.example", "C-1")), `code="1000"`)

	const n = 8
	conns := make([]net.Conn, n)
	for i := range conns {
		conns[i] = connAs(t, addr, "reg-a")
	}
	var (
		mu   sync.Mutex
		resp []string
		wg   sync.WaitGroup
	)
	for i := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := sendFrame(t, conns[i], domRenew("race.example", "2027-01-15", "1", "y", fmt.Sprintf("R-%d", i)))
			mu.Lock()
			resp = append(resp, r)
			mu.Unlock()
		}()
	}
	wg.Wait()

	ok, stale := 0, 0
	for _, r := range resp {
		switch codeOf(r) {
		case "1000":
			ok++
		case "2306":
			stale++
		}
	}
	assert.Equal(t, 1, ok, "responses: %v", resp)
	assert.Equal(t, n-1, stale, "responses: %v", resp)
	assert.Contains(t, roundTrip(t, setup, domInfo("race.example", "", "", "I-1")), `<domain:exDate>2028-01-15T10:00:00Z</domain:exDate>`)
	require.NoError(t, s.global.CheckInvariants())
}

func TestConcurrentContactDeleteVsDomainCreateWire(t *testing.T) {
	s := New(fixedCfg(t))
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	b := connAs(t, addr, "reg-a")

	for i := range 20 {
		id := fmt.Sprintf("cx%02d", i)
		require.Contains(t, roundTrip(t, a, validContact(id, "CC-"+id)), `code="1000"`)

		var delResp, createResp string
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			delResp = sendFrame(t, a, objCmd("contact", "delete", "<contact:id>"+id+"</contact:id>", "CD-"+id))
		}()
		go func() {
			defer wg.Done()
			body := fmt.Sprintf("<domain:name>r%02d.example</domain:name><domain:registrant>%s</domain:registrant>", i, id)
			createResp = sendFrame(t, b, objCmd("domain", "create", body, "DC-"+id))
		}()
		wg.Wait()

		del, cr := codeOf(delResp), codeOf(createResp)
		okPair := (del == "1000" && cr == "2303") || (del == "2305" && cr == "1000")
		if !okPair {
			t.Errorf("round %d: delete=%s create=%s\n%s\n%s", i, del, cr, strings.TrimSpace(delResp), strings.TrimSpace(createResp))
		}
	}
	require.NoError(t, s.global.CheckInvariants())
}

func TestConcurrentTransferWire(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.TransferWindow = 2 * time.Second
	s := New(cfg)
	addr := startServer(t, s)
	setup := connAs(t, addr, "reg-a")
	ensureRegistrant(t, setup)
	names := []string{"t1.example", "t2.example", "t3.example", "t4.example"}
	for i, n := range names {
		require.Contains(t, roundTrip(t, setup, domCreatePW(n, "pw-"+n, fmt.Sprintf("C-%d", i))), `code="1000"`)
	}

	allowed := map[string]bool{"1000": true, "1001": true, "1300": true, "1301": true, "2106": true, "2201": true,
		"2202": true, "2300": true, "2301": true, "2303": true, "2304": true}
	var wg sync.WaitGroup
	for gi, id := range []string{"reg-a", "reg-b", "reg-c"} {
		c := connAs(t, addr, id)
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewPCG(uint64(gi)+1, 99))
			for i := 0; i < 150; i++ {
				n := names[rng.IntN(len(names))]
				tr := fmt.Sprintf("G%d-%d", gi, i)
				var req string
				switch rng.IntN(7) {
				case 0:
					req = domTransfer(n, "request", "pw-"+n, "", "", tr)
				case 1:
					req = domTransfer(n, "approve", "", "", "", tr)
				case 2:
					req = domTransfer(n, "reject", "", "", "", tr)
				case 3:
					req = domTransfer(n, "cancel", "", "", "", tr)
				case 4:
					req = domTransfer(n, "query", "", "", "", tr)
				case 5:
					req = pollFrame("req", "", tr)
				default:
					req = pollFrame("ack", "1", tr)
				}
				resp := sendFrame(t, c, req)
				if code := codeOf(resp); !allowed[code] {
					t.Errorf("unexpected code %q for %s: %s", code, req, resp)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			s.Clock().Advance(time.Second)
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
	require.NoError(t, s.global.CheckInvariants())
}
