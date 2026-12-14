//go:build unit

package eppsim

import (
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

var svTRIDNormRe = regexp.MustCompile(`mock-\d+`)

func normSv(s string) string { return svTRIDNormRe.ReplaceAllString(normalise([]byte(s)), "mock-N") }

// readClosed reports whether the server closed the connection.
func readClosed(t *testing.T, c net.Conn) bool {
	t.Helper()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err := frame.ReadFrame(c)
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.ECONNRESET)
}

// nsForms renders one object command in prefixed, alternate-prefix and default-namespace form.
// body is given as local-name element content using the placeholder "P:" for the prefix.
func nsForms(obj, op, ns, body, clTRID string) []string {
	forms := make([]string, 0, 3)
	for _, f := range []struct{ tag, decl, prefix string }{
		{obj + ":" + op, "xmlns:" + obj + `="` + ns + `"`, obj + ":"},
		{"d:" + op, `xmlns:d="` + ns + `"`, "d:"},
		{op, `xmlns="` + ns + `"`, ""},
	} {
		b := strings.ReplaceAll(body, "P:", f.prefix)
		forms = append(forms, eppCmd("<"+op+"><"+f.tag+" "+f.decl+">"+b+"</"+f.tag+"></"+op+">", clTRID))
	}
	return forms
}

func TestNamespaceFormsClassifiedIdentically(t *testing.T) {
	cases := []struct {
		op, body string
		want     []string
	}{
		{"check", `<P:name>a.example</P:name><P:name>b.example</P:name>`,
			[]string{`<domain:name avail="1">a.example</domain:name>`, `<domain:name avail="1">b.example</domain:name>`}},
		{"create", `<P:name>a.example</P:name>`, []string{`code="1000"`, `<clTRID>NS-1</clTRID>`}},
		{"info", `<P:name>a.example</P:name>`, []string{`code="1000"`, `<clTRID>NS-1</clTRID>`}},
	}
	for _, tc := range cases {
		t.Run(tc.op, func(t *testing.T) {
			addr := startServer(t, New(Config{Mode: ModeStateless}))
			var first string
			for i, req := range nsForms("domain", tc.op, domNS, tc.body, "NS-1") {
				c := dialServer(t, addr)
				got := normSv(roundTrip(t, c, req))
				for _, w := range tc.want {
					assert.Contains(t, got, w, "form %d", i)
				}
				if i == 0 {
					first = got
				} else {
					assert.Equal(t, first, got, "form %d", i)
				}
			}
		})
	}
}

func TestDefaultNamespaceCheckDedupAndEscape(t *testing.T) {
	addr := startServer(t, New(Config{Mode: ModeStateless}))
	c := dialServer(t, addr)
	req := eppCmd(`<check><check xmlns="`+domNS+`"><name>a&amp;b.example</name><name>a&amp;b.example</name><name>  c.example </name></check></check>`, "NS-2")
	got := roundTrip(t, c, req)
	assert.Equal(t, 1, strings.Count(got, `>a&amp;b.example</domain:name>`), got)
	assert.Equal(t, 1, strings.Count(got, `>c.example</domain:name>`), got)
}

func TestMismatchFiresForAllForms(t *testing.T) {
	addr := startServer(t, New(Config{Profile: fault.FaultProfile{FaultMismatch: "domain:create"}, Mode: ModeStateless}))
	for i, req := range nsForms("domain", "create", domNS, `<P:name>a.example</P:name>`, "M-1") {
		c := dialServer(t, addr)
		assert.Contains(t, roundTrip(t, c, req), "mismatch-sentinel.example", "form %d", i)
	}
	addr = startServer(t, New(Config{Profile: fault.FaultProfile{FaultMismatch: "contact:create"}, Mode: ModeStateless}))
	c := dialServer(t, addr)
	req := nsForms("contact", "create", conNS, `<P:id>C1</P:id>`, "M-2")[1]
	assert.Contains(t, roundTrip(t, c, req), "MISMATCH-C")
}

func TestPerOpGlobs(t *testing.T) {
	addr := startServer(t, New(Config{Profile: fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "*:create", Mismatch: true}}}, Mode: ModeStateless}))
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, nsForms("domain", "create", domNS, `<P:name>a.example</P:name>`, "G-1")[1]), "mismatch-sentinel.example")
	assert.Contains(t, roundTrip(t, c, nsForms("contact", "create", conNS, `<P:id>C1</P:id>`, "G-2")[2]), "MISMATCH-C")
	assert.Contains(t, roundTrip(t, c, nsForms("domain", "info", domNS, `<P:name>a.example</P:name>`, "G-3")[1]), `code="1000"`)

	addr = startServer(t, New(Config{Profile: fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:*", Disconnect: true}}}, Mode: ModeStateless}))
	c = dialServer(t, addr)
	require.NoError(t, frame.WriteFrame(c, []byte(nsForms("domain", "info", domNS, `<P:name>a.example</P:name>`, "G-4")[1])))
	assert.True(t, readClosed(t, c))
}

func TestPollStillUnknown(t *testing.T) {
	addr := startServer(t, New(Config{Mode: ModeStateless}))
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P-1")), `code="2000"`)
}

func TestCommandVocabularyInSync(t *testing.T) {
	assert.Equal(t, fault.CommandNames(), command.CommandNames())
}
