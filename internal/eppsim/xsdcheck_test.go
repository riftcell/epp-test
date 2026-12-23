//go:build unit

package eppsim

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppxsd"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

// hookRec records hook calls and log lines.
type hookRec struct {
	mu     sync.Mutex
	frames [][]byte
	issues [][]string
	logs   []string
}

func (h *hookRec) hook(f []byte, is []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.frames = append(h.frames, f)
	h.issues = append(h.issues, is)
}

func (h *hookRec) logf(format string, args ...any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, strings.TrimSpace(sprintf(format, args...)))
}

func (h *hookRec) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.frames)
}

func (h *hookRec) logged(sub string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func sprintf(f string, a ...any) string {
	return strings.TrimSpace(fmt.Sprintf(f, a...))
}

// invalidResponse is a response frame without the mandatory trID.
const invalidResponse = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>ok</msg></result></response></epp>`

func xsdServer(t *testing.T, cfg Config, h *hookRec) *Server {
	t.Helper()
	cfg.Logf = h.logf
	cfg.ResponseCheckHook = h.hook
	return New(cfg)
}

func renderMetrics(s *Server) string { return string(s.metrics.Render(metrics.Gauges{})) }

func TestCheckResponseDisabledIsNoop(t *testing.T) {
	h := &hookRec{}
	s := New(Config{Logf: h.logf})
	before := bundleLoadsNow()
	s.checkResponse([]byte(invalidResponse), srcGenerated, true)
	require.Equal(t, before, bundleLoadsNow(), "a disabled check must not load the bundle")
	require.Empty(t, h.logs)
	require.NotContains(t, renderMetrics(s), "epp_mock_xsd")
}

func TestCheckResponseInvalidLogsCountsAndCallsHook(t *testing.T) {
	h := &hookRec{}
	s := xsdServer(t, Config{}, h)
	s.checkResponse([]byte(invalidResponse), srcGenerated, true)
	require.Equal(t, 1, h.count())
	require.NotEmpty(t, h.issues[0])
	require.True(t, h.logged("xsd: invalid response ("))
	require.Contains(t, renderMetrics(s), `epp_mock_xsd_failures_total{direction="response",outcome="logged"} 1`)
}

func TestCheckResponseValidIsSilent(t *testing.T) {
	h := &hookRec{}
	s := xsdServer(t, Config{}, h)
	s.checkResponse(greeting(), srcGenerated, true)
	require.Equal(t, 0, h.count())
	require.False(t, h.logged("xsd:"))
}

func TestCheckResponseSkipsResponseToInvalidRequest(t *testing.T) {
	h := &hookRec{}
	s := xsdServer(t, Config{}, h)
	s.checkResponse([]byte(invalidResponse), srcGenerated, false)
	require.Equal(t, 0, h.count())
	require.False(t, h.logged("xsd:"))
	require.Contains(t, renderMetrics(s), `epp_mock_xsd_failures_total{direction="response",outcome="logged"} 0`)
}

func TestCheckResponseReplayAndFixtureSources(t *testing.T) {
	h := &hookRec{}
	s := xsdServer(t, Config{}, h)
	s.checkResponse([]byte(invalidResponse), srcReplay, true)
	s.checkResponse([]byte(invalidResponse), srcFixture, true)
	require.Equal(t, 0, h.count())

	h2 := &hookRec{}
	s2 := xsdServer(t, Config{ValidateReplayed: true}, h2)
	s2.checkResponse([]byte(invalidResponse), srcReplay, true)
	require.Equal(t, 1, h2.count())
}

func TestRequestSchemaValidFalseForShortClTRID(t *testing.T) {
	h := &hookRec{}
	s := xsdServer(t, Config{}, h)
	require.False(t, s.requestSchemaValid(helloLikeCmd("ab")))
	require.True(t, s.requestSchemaValid(helloLikeCmd("abc-123")))
	require.NoError(t, func() error { _, err := eppxsd.Bundle(); return err }())
	off := New(Config{})
	require.True(t, off.requestSchemaValid(helloLikeCmd("ab")), "feature off: always true")
	require.False(t, h.logged("xsd:"), "requestSchemaValid never logs")
}

func helloLikeCmd(clTRID string) string {
	return eppCmd(`<poll op="req"/>`, clTRID)
}

// A response echoing a 2-char clTRID is left unchecked; the next valid request is checked normally.
func TestCheckResponseWireShortClTRIDUnchecked(t *testing.T) {
	h := &hookRec{}
	s := xsdServer(t, fixedCfg(t), h)
	addr := startServer(t, s)
	c := dialServer(t, addr)
	roundTrip(t, c, loginAs("reg-a", "pw", "LOGIN-1"))
	roundTrip(t, c, eppCmd(`<poll op="req"/>`, "ab"))
	roundTrip(t, c, eppCmd(`<poll op="req"/>`, "OK-0001"))
	require.Equal(t, 0, h.count(), "generated responses are schema-valid")
	require.False(t, h.logged("xsd:"))
}

// Frames produced by the fault engine are never checked, and the original bytes are left untouched.
func TestCheckResponseSkipsFaultInjected(t *testing.T) {
	h := &hookRec{}
	cfg := fixedCfg(t)
	cfg.Profile = fault.FaultProfile{MalformedFrame: "garbage"}
	s := xsdServer(t, cfg, h)
	addr := startServer(t, s)
	c := dialServer(t, addr)
	roundTrip(t, c, loginAs("reg-a", "pw", "LOGIN-1"))
	for i := 0; i < 3; i++ {
		_, _ = c.Write([]byte{}) //nolint:errcheck // keep the conn used
		_ = roundTripLoose(c, eppCmd(`<poll op="req"/>`, "OK-0002"))
	}
	require.Equal(t, 0, h.count(), "fault-injected output must not reach the hook")
	require.False(t, h.logged("xsd:"))
}

func bundleLoadsNow() int64 {
	bundleLoadsMu.Lock()
	defer bundleLoadsMu.Unlock()
	return bundleLoads
}

// roundTripLoose writes a frame and reads one reply, tolerating the garbage the fault profile sends.
func roundTripLoose(c net.Conn, req string) error {
	if err := frame.WriteFrame(c, []byte(req)); err != nil {
		return err
	}
	_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond)) //nolint:errcheck // test
	_, err := frame.ReadFrame(c)
	return err
}

// requestSchemaValid reports whether the request frame is schema-valid. It is true when the check is off or
// the validator is unavailable, and it never logs, counts or rejects.
func (s *Server) requestSchemaValid(xmlStr string) bool {
	if !s.cfg.ValidateResponses && s.cfg.ResponseCheckHook == nil {
		return true
	}
	v := s.validator()
	if v == nil {
		return true
	}
	return v.Validate([]byte(xmlStr), eppxsd.DirRequest).OK()
}
