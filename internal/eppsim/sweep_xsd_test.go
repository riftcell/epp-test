//go:build unit

package eppsim

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppxsd"
	"github.com/riftcell/epp-test/pkg/epp/frame"
)

// sweepFrames is the conformance command set: every command family plus the error paths the scenarios use.
func sweepFrames() []string {
	return []string{
		helloFrame(),
		eppCmd(`<poll op="req"/>`, "SW-0"), // 2201-style or empty queue depending on profile
		validContact(testRegistrant, "SW-1"),
		validContact(testRegistrant, "SW-2"), // 2302
		contactInfo(testRegistrant, "", "SW-3"),
		contactInfo("nope-1", "", "SW-4"), // 2303
		contactCheck(testRegistrant, "SW-5"),
		contactUpdate(testRegistrant, `<contact:chg><contact:voice>+49.301234568</contact:voice></contact:chg>`, "SW-6"),
		hostCreate("ns1.example.com", "SW-7", "192.0.2.1"),
		hostCreate("ns1.example.com", "SW-8", "192.0.2.1"), // 2302
		hostInfo("ns1.example.com", "SW-9"),
		hostInfo("ns9.example.com", "SW-10"), // 2303
		hostCheck("ns1.example.com", "SW-11"),
		hostUpdate("ns1.example.com", `<host:add><host:addr ip="v4">192.0.2.2</host:addr></host:add>`, "SW-12"),
		domCreate("example.com", "SW-13"),
		domCreate("example.com", "SW-14"), // 2302
		objCmd("domain", "create", ``, "SW-15"),
		domCreateNS("ns.example.com", "SW-16", "ns1.example.com"),
		domCheck("example.com", "SW-17"),
		domInfo("example.com", "", "", "SW-18"),
		domInfo("missing.example", "", "", "SW-19"), // 2303
		domUpdate("example.com", `<domain:add><domain:ns><domain:hostObj>ns1.example.com</domain:hostObj></domain:ns></domain:add>`, "SW-20"),
		domRenew("example.com", "2027-01-15", "1", "y", "SW-21"),
		domRenew("example.com", "1999-01-01", "1", "y", "SW-22"), // 2306
		domTransfer("example.com", "query", "", "", "", "SW-23"),
		domTransfer("example.com", "request", "bad-pw", "", "", "SW-24"),
		hostUpdate("ns1.example.com", `<host:rem><host:addr ip="v4">192.0.2.2</host:addr></host:rem>`, "SW-25"),
		domDelete("ns.example.com", "SW-26"),
		domDelete("example.com", "SW-27"),
		hostCreate("ns2.example.com", "SW-28"),
		eppCmd(`<poll op="ack" msgID="1"/>`, "SW-29"),
		eppCmd(`<poll op="req"/>`, "SW-30"),
		`<?xml version="1.0"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><bogus/></command></epp>`, // 2000/2001
		logoutFrame("SW-31"),
	}
}

// sweepCollector accumulates distinct violations over all frames.
type sweepCollector struct {
	v      eppxsd.Validator
	issues map[string]string
	n      int
}

func (c *sweepCollector) server(label, frameName string, b []byte) {
	c.n++
	res := c.v.Validate(b, eppxsd.DirResponse)
	for _, is := range res.Issues {
		key := fmt.Sprintf("%s: %s %s", label, is.Path, is.Reason)
		if _, ok := c.issues[key]; !ok {
			c.issues[key] = frameName
		}
	}
}

func (c *sweepCollector) report(t *testing.T) {
	t.Helper()
	keys := make([]string, 0, len(c.issues))
	for k := range c.issues {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString("  " + k + "\n")
	}
	require.Empty(t, keys, "%d server frames checked; schema violations:\n%s", c.n, sb.String())
}

func sweepRead(t *testing.T, c net.Conn) []byte {
	t.Helper()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	b, err := frame.ReadFrame(c)
	require.NoError(t, err)
	return b
}

// TestSweepGeneratedFramesValidate drives the mock through the conformance command set in every profile and mode
// and validates every server frame against the embedded schemas. There is no allow-list. Responses to a request
// that is itself schema-invalid are not checked: echoed client data (for example a short clTRID) is not a mock bug.
func TestSweepGeneratedFramesValidate(t *testing.T) {
	v, err := eppxsd.Bundle()
	require.NoError(t, err)
	col := &sweepCollector{v: v, issues: map[string]string{}}

	type run struct {
		label string
		cfg   func() Config
	}
	var runs []run
	for _, p := range v14Profiles {
		runs = append(runs, run{"stateful-" + p, func() Config { return v14Cfg(t, p) }})
	}
	runs = append(runs, run{"stateless", func() Config { return Config{Mode: ModeStateless} }})

	for _, r := range runs {
		t.Run(r.label, func(t *testing.T) {
			s := New(r.cfg())
			addr := startServer(t, s)
			c, err := net.Dial("tcp", addr)
			require.NoError(t, err)
			t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
			col.server(r.label, "greeting", sweepRead(t, c))

			// Pre-login command: expect an unauthorized style error.
			pre := validContact("pre-1", "SW-PRE")
			require.NoError(t, frame.WriteFrame(c, []byte(pre)))
			col.server(r.label, "pre-login", sweepRead(t, c))

			require.NoError(t, frame.WriteFrame(c, []byte(loginAs("reg-a", "pw", "LOGIN-1"))))
			col.server(r.label, "login", sweepRead(t, c))
			require.NoError(t, frame.WriteFrame(c, []byte(loginAs("reg-a", "pw", "LOGIN-2"))))
			col.server(r.label, "login-again", sweepRead(t, c))

			for i, req := range sweepFrames() {
				if err := frame.WriteFrame(c, []byte(req)); err != nil {
					break
				}
				if err := c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
					break
				}
				resp, err := frame.ReadFrame(c)
				if err != nil {
					break
				}
				if !v.Validate([]byte(req), eppxsd.DirRequest).OK() {
					continue
				}
				col.server(r.label, fmt.Sprintf("req#%d", i), resp)
			}
		})
	}
	col.report(t)
}
