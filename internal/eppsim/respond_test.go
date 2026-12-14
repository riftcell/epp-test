//go:build unit

package eppsim

import (
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/epp/frame"
)

// wellFormed fails the test unless b is well-formed XML under a strict decoder.
func wellFormed(t *testing.T, b []byte) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(string(b)))
	dec.Strict = true
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		require.NoError(t, err, "response must be well-formed XML: %s", b)
	}
}

var timeRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T[\d:]+Z`)

func TestGoldenMismatchResponses(t *testing.T) {
	s := New(Config{})
	s.svTRID.Store(10)
	got := timeRe.ReplaceAllString(string(s.domainMismatchCreDataResp("ABC-123")), "T")
	assert.Equal(t, goldHead+"<result code=\"1000\"><msg>Command completed successfully</msg></result><resData><domain:creData xmlns:domain=\"urn:ietf:params:xml:ns:domain-1.0\"><domain:name>mismatch-sentinel.example</domain:name><domain:crDate>T</domain:crDate><domain:exDate>T</domain:exDate></domain:creData></resData><trID><clTRID>ABC-123</clTRID><svTRID>mock-11</svTRID></trID>"+goldTail, got)
	got = timeRe.ReplaceAllString(string(s.contactMismatchCreDataResp("ABC-123")), "T")
	assert.Equal(t, goldHead+"<result code=\"1000\"><msg>Command completed successfully</msg></result><resData><contact:creData xmlns:contact=\"urn:ietf:params:xml:ns:contact-1.0\"><contact:id>MISMATCH-C</contact:id><contact:crDate>T</contact:crDate></contact:creData></resData><trID><clTRID>ABC-123</clTRID><svTRID>mock-12</svTRID></trID>"+goldTail, got)
}

func TestClTRIDEscaping(t *testing.T) {
	s := New(Config{})
	type trid struct {
		V string `xml:"response>trID>clTRID"`
	}
	resp := string(s.resp1000(echoCltrid(`<clTRID>a&amp;b&quot;c&gt;</clTRID>`)))
	assert.Contains(t, resp, `<clTRID>a&amp;b&#34;c&gt;</clTRID>`)
	var got trid
	require.NoError(t, xml.Unmarshal([]byte(resp), &got))
	assert.Equal(t, `a&b"c>`, got.V)

	resp = string(s.resp1000(echoCltrid(`<clTRID>x&y</clTRID>`)))
	assert.Contains(t, resp, `<clTRID>x&amp;y</clTRID>`)
	wellFormed(t, []byte(resp))
}

func TestResponsesWellFormedUnderHostileInput(t *testing.T) {
	s := New(Config{})
	hostile := []string{`<injected/>`, `a<b>c&"d`, `</clTRID><x/>`, `]]>`, "\x00", "\xff\xfe"}
	for _, h := range hostile {
		wellFormed(t, s.resp1000(h))
		wellFormed(t, s.resp1500(h))
		wellFormed(t, s.buildResp(2200, "Authentication error; server closing connection", h))
		wellFormed(t, s.domainMismatchCreDataResp(h))
		wellFormed(t, s.contactMismatchCreDataResp(h))
		assert.NotContains(t, string(s.resp1000(h)), "<injected")
	}
	for _, req := range []string{
		`<domain:name>a<b>c&"d</domain:name>`,
		`<domain:name>evil</domain:name></domain:cd><injected/></domain:name>`,
		`<domain:name>&lt;injected/&gt;</domain:name>`,
	} {
		out := s.domainCheckResp(req)
		wellFormed(t, out)
		assert.NotContains(t, string(out), "<injected")
	}
}

func FuzzResponseBuilders(f *testing.F) {
	for _, s := range []string{"ABC-123", "<", "&", `"`, "]]>", "</clTRID><x/>", "\x00", "\xff\xfe"} {
		f.Add(s, s)
	}
	s := New(Config{})
	plain := regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	f.Fuzz(func(t *testing.T, clTRID, name string) {
		out := s.resp1000(clTRID)
		wellFormed(t, out)
		if plain.MatchString(clTRID) {
			assert.Contains(t, string(out), "<clTRID>"+clTRID+"</clTRID>")
		}
		wellFormed(t, s.domainCheckResp("<domain:name>"+name+"</domain:name>"))
	})
}

func FuzzCheckResponse(f *testing.F) {
	for _, n := range []string{"a.example", "<", "&", "&amp;", "]]>", "</d:name><injected/>", "\x00", "\xff\xfe", "  spaced  "} {
		f.Add(n)
	}
	s := New(Config{})
	f.Fuzz(func(t *testing.T, name string) {
		frameXML := `<?xml version="1.0"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check>` +
			`<d:check xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:name>` + name +
			`</d:name></d:check></check></command></epp>`
		res := command.Parse([]byte(frameXML))
		if res.Name != "domain:check" {
			assert.True(t, res.Legacy || res.Guard != command.GuardNone)
			return
		}
		out := s.domainCheckRespDecoded(res.Names)
		wellFormed(t, out)
		assert.NotContains(t, string(out), "<injected")
		assert.Contains(t, string(out), "<domain:chkData")
	})
}

func TestHandleConnOversize(t *testing.T) {
	srv, cli := net.Pipe()
	done := make(chan struct{})
	go func() { New(Config{MaxFrame: 16, Mode: ModeStateless}).handleConn(srv); close(done) }()

	_, err := frame.ReadFrame(cli) // greeting
	require.NoError(t, err)
	hdr := make([]byte, 4)
	binary.BigEndian.PutUint32(hdr, 4+17)
	_, err = cli.Write(hdr)
	require.NoError(t, err)

	require.NoError(t, cli.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = cli.Read(make([]byte, 1))
	assert.Error(t, err)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return after oversize frame")
	}
}

func TestHandleConnInLimit(t *testing.T) {
	srv, cli := net.Pipe()
	done := make(chan struct{})
	go func() { New(Config{MaxFrame: 16, Mode: ModeStateless}).handleConn(srv); close(done) }()
	t.Cleanup(func() { _ = cli.Close(); <-done }) //nolint:errcheck // test teardown

	_, err := frame.ReadFrame(cli)
	require.NoError(t, err)
	payload := []byte("<hello/>        ")
	require.Len(t, payload, 16)
	require.NoError(t, frame.WriteFrame(cli, payload))
	require.NoError(t, cli.SetReadDeadline(time.Now().Add(2*time.Second)))
	resp, err := frame.ReadFrame(cli)
	require.NoError(t, err)
	assert.Contains(t, string(resp), "greeting")
}
