//go:build unit

package eppsim

import (
	"crypto/tls"
	"encoding/binary"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

var update = flag.Bool("update", false, "rewrite testdata/golden/*.golden from current output")

const (
	xmlDecl = `<?xml version="1.0" encoding="UTF-8" standalone="no"?>`
	eppNS   = "urn:ietf:params:xml:ns:epp-1.0"
	domNS   = "urn:ietf:params:xml:ns:domain-1.0"
	conNS   = "urn:ietf:params:xml:ns:contact-1.0"
	hostNS  = "urn:ietf:params:xml:ns:host-1.0"
)

var (
	goldenTimeRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`)
	goldenSvRe   = regexp.MustCompile(`mock-\d+`)
)

func eppCmd(inner, clTRID string) string {
	s := xmlDecl + `<epp xmlns="` + eppNS + `"><command>` + inner
	if clTRID != "" {
		s += `<clTRID>` + clTRID + `</clTRID>`
	}
	return s + `</command></epp>`
}

func objCmd(obj, op, body, clTRID string) string {
	ns := map[string]string{"domain": domNS, "contact": conNS, "host": hostNS}[obj]
	open, closeTag := "<"+op+">", "</"+op+">"
	if op == "transfer" {
		open = `<transfer op="request">`
	}
	return eppCmd(open+"<"+obj+":"+op+" xmlns:"+obj+`="`+ns+`">`+body+"</"+obj+":"+op+">"+closeTag, clTRID)
}

func objBody(obj, op string) string {
	switch obj {
	case "domain":
		if op == "renew" {
			return `<domain:name>a.example</domain:name><domain:curExpDate>2027-01-01</domain:curExpDate><domain:period unit="y">1</domain:period>`
		}
		return `<domain:name>a.example</domain:name>`
	case "contact":
		return `<contact:id>C1</contact:id>`
	}
	return `<host:name>ns1.a.example</host:name>`
}

func loginFrame(clTRID string) string {
	return eppCmd(`<login><clID>u</clID><pw>p</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>`+domNS+`</objURI></svcs></login>`, clTRID)
}

func logoutFrame(clTRID string) string { return eppCmd(`<logout/>`, clTRID) }

func helloFrame() string { return xmlDecl + `<epp xmlns="` + eppNS + `"><hello/></epp>` }

func opsFrames(obj string, ops []string, prefix string) []string {
	var out []string
	for i, op := range ops {
		out = append(out, objCmd(obj, op, objBody(obj, op), prefix+"-"+strconv.Itoa(i+1)))
	}
	return out
}

func domainInfo(clTRID string) string {
	return objCmd("domain", "info", objBody("domain", "info"), clTRID)
}

type goldenScenario struct {
	name     string
	profile  fault.FaultProfile
	maxFrame int
	frames   []string
}

func goldenScenarios() []goldenScenario {
	allOps := []string{"create", "info", "update", "delete", "renew", "transfer"}
	chk := func(names []string, id string) string {
		b := ""
		for _, n := range names {
			b += "<domain:name>" + n + "</domain:name>"
		}
		return objCmd("domain", "check", b, id)
	}

	return []goldenScenario{
		{name: "greeting"},
		{name: "hello", frames: []string{helloFrame()}},
		{name: "login_logout", frames: []string{loginFrame("LGN-1"), logoutFrame("LGT-1")}},
		{name: "login_no_cltrid", frames: []string{loginFrame("")}},
		{name: "domain_check_single", frames: []string{chk([]string{"a.example"}, "CHK-1")}},
		{name: "domain_check_multi", frames: []string{chk([]string{"a.example", "b.example", "a.example"}, "CHK-2")}},
		{name: "domain_check_empty", frames: []string{objCmd("domain", "check", "", "CHK-3")}},
		{name: "domain_check_escaped", frames: []string{chk([]string{"a&amp;b.example"}, "CHK-4")}},
		{name: "domain_ops", frames: append([]string{loginFrame("L1")}, opsFrames("domain", allOps, "D")...)},
		{name: "contact_ops", frames: opsFrames("contact", append([]string{"check"}, allOps...), "C")},
		{name: "host_ops", frames: opsFrames("host", append([]string{"check"}, allOps...), "H")},
		{name: "poll", frames: []string{eppCmd(`<poll op="req"/>`, "P-1"), eppCmd(`<poll op="ack" msgID="1"/>`, "P-2")}},
		{name: "unknown_command", frames: []string{eppCmd(`<foo/>`, "UNK-1"), eppCmd(`<foo/>`, "domain:x")}},
		{name: "no_cltrid", frames: []string{domainInfo("")}},
		{name: "cltrid_escaping", frames: []string{domainInfo("a&amp;b&lt;c")}},
		{name: "undeclared_prefix", frames: []string{`<epp><command><info><domain:info><domain:name>a.example</domain:name></domain:info></info><clTRID>U-1</clTRID></command></epp>`}},
		{name: "prefixed_epp_root", frames: []string{`<e:epp xmlns:e="` + eppNS + `"><e:command><e:info><domain:info xmlns:domain="` + domNS + `"><domain:name>a.example</domain:name></domain:info></e:info><e:clTRID>E-1</e:clTRID></e:command></e:epp>`}},
		{name: "malformed_legacy", frames: []string{`<epp><command><info><domain:info><domain:name>a.example`, "hello world", ""}},
		{name: "mismatch_domain_create", profile: fault.FaultProfile{FaultMismatch: "domain:create"}, frames: []string{
			objCmd("domain", "create", objBody("domain", "create"), "M-1"),
			objCmd("contact", "create", objBody("contact", "create"), "M-2"),
			objCmd("domain", "check", objBody("domain", "check"), "M-3")}},
		{name: "mismatch_contact_create", profile: fault.FaultProfile{FaultMismatch: "contact:create"}, frames: []string{objCmd("contact", "create", objBody("contact", "create"), "M-4")}},
		{name: "mismatch_no_template", profile: fault.FaultProfile{FaultMismatch: "domain:info"}, frames: []string{domainInfo("M-5")}},
		{name: "per_op_mismatch", profile: fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "contact:create", Mismatch: true}}}, frames: []string{objCmd("contact", "create", objBody("contact", "create"), "M-6")}},
		{name: "per_op_delay", profile: fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:info", Delay: "50ms"}}}, frames: []string{domainInfo("PD-1")}},
		{name: "per_op_disconnect", profile: fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:delete", Disconnect: true}}}, frames: []string{domainInfo("PX-1"), objCmd("domain", "delete", objBody("domain", "delete"), "PX-2")}},
		{name: "login_always", profile: fault.FaultProfile{LoginMode: "always"}, frames: []string{loginFrame("LA-1"), loginFrame("LA-2")}},
		{name: "login_flap", profile: fault.FaultProfile{LoginMode: "flap", LoginFailCount: 2}, frames: []string{loginFrame("LF-1"), loginFrame("LF-2"), loginFrame("LF-3")}},
		{name: "login_hang", profile: fault.FaultProfile{LoginMode: "hang"}, frames: []string{loginFrame("LH-1"), domainInfo("LH-2")}},
		{name: "login_disconnect", profile: fault.FaultProfile{LoginMode: "disconnect"}, frames: []string{loginFrame("LD-1")}},
		{name: "disconnect_after_2", profile: fault.FaultProfile{DisconnectAfter: 2}, frames: []string{helloFrame(), domainInfo("DA-1"), domainInfo("DA-2")}},
		{name: "disconnect_pre_greeting", profile: fault.FaultProfile{DisconnectAt: "pre-greeting"}},
		{name: "disconnect_post_greeting", profile: fault.FaultProfile{DisconnectAt: "post-greeting"}},
		{name: "response_delay_global", profile: fault.FaultProfile{ResponseDelay: "20ms"}, frames: []string{helloFrame(), domainInfo("RD-1")}},
		{name: "malformed_invalid_xml", profile: fault.FaultProfile{MalformedFrame: "invalid_xml"}, frames: []string{loginFrame("MF-1"), domainInfo("MF-2"), domainInfo("MF-3")}},
		{name: "malformed_garbage", profile: fault.FaultProfile{MalformedFrame: "garbage"}, frames: []string{loginFrame("MF-1"), domainInfo("MF-2"), domainInfo("MF-3")}},
		{name: "malformed_length_overflow", profile: fault.FaultProfile{MalformedFrame: "length_overflow"}, frames: []string{loginFrame("MF-1"), domainInfo("MF-2")}},
		{name: "oversize_frame", maxFrame: 64, frames: []string{strings.Repeat("x", 65)}},
	}
}

func normalise(b []byte) string {
	return goldenTimeRe.ReplaceAllString(string(b), "<TIME>")
}

func isClosedErr(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed)
}

// readOne reads one frame and renders it as a single transcript line.
func readOne(conn net.Conn, wait time.Duration) string {
	if err := conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		return "S <closed>"
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return "S <timeout>"
		}
		return "S <closed>"
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n < 4 {
		return "S <short header=" + strconv.FormatUint(uint64(n), 10) + "> \"\""
	}
	body := make([]byte, n-4)
	if got, err := io.ReadFull(conn, body); err != nil {
		return "S <short header=" + strconv.FormatUint(uint64(n), 10) + "> " + strconv.Quote(normalise(body[:got]))
	}
	return "S " + strconv.Quote(normalise(body))
}

func lineClosed(line string) bool {
	return strings.HasPrefix(line, "S <closed>") || strings.HasPrefix(line, "S <short")
}

func runTranscript(t *testing.T, addr string, tlsMode bool, sc goldenScenario) string {
	t.Helper()
	var conn net.Conn
	var err error
	if tlsMode {
		d := &net.Dialer{Timeout: 2 * time.Second}
		conn, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // self-signed mock under test
	} else {
		conn, err = net.DialTimeout("tcp", addr, 2*time.Second)
	}
	require.NoError(t, err)
	defer func() {
		// Close error is irrelevant: the transcript is already captured.
		_ = conn.Close()
	}()

	var lines []string
	line := readOne(conn, 2*time.Second)
	lines = append(lines, line)
	closed := lineClosed(line)

	for _, f := range sc.frames {
		if closed {
			break
		}
		if werr := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); werr != nil {
			lines = append(lines, "S <closed>")
			closed = true
			break
		}
		if werr := frame.WriteFrame(conn, []byte(f)); werr != nil {
			if isClosedErr(werr) {
				lines = append(lines, "S <closed>")
				closed = true
				break
			}
			require.NoError(t, werr)
		}
		lines = append(lines, "C "+strconv.Quote(f))
		line = readOne(conn, 500*time.Millisecond)
		lines = append(lines, line)
		closed = lineClosed(line)
	}

	switch {
	case closed:
		lines = append(lines, "END closed")
	default:
		probe := readOne(conn, 200*time.Millisecond)
		switch {
		case probe == "S <timeout>":
			lines = append(lines, "END open")
		case lineClosed(probe):
			lines = append(lines, "END closed")
		default:
			lines = append(lines, "END unexpected "+probe)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestGoldenTranscripts(t *testing.T) {
	extAddr := os.Getenv("EPP_GOLDEN_TLS_ADDR")
	if extAddr != "" {
		require.False(t, *update, "-update is not allowed in external mode")
	}
	for _, sc := range goldenScenarios() {
		t.Run(sc.name, func(t *testing.T) {
			// Not parallel: the v1.2.2 svTRID counter is process-global.
			var got string
			path := filepath.Join("testdata", "golden", sc.name+".golden")
			if extAddr != "" {
				eligible := reflectZero(sc.profile) && sc.maxFrame == 0
				if !eligible {
					t.Skip("fault/limit scenario not applicable to external server")
				}
				got = runTranscript(t, extAddr, true, sc)
				want, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, goldenSvRe.ReplaceAllString(string(want), "mock-<N>"), goldenSvRe.ReplaceAllString(got, "mock-<N>"))
				return
			}
			addr := goldenServer(t, sc.profile, sc.maxFrame)
			got = runTranscript(t, addr, false, sc)
			if *update {
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
				return
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), got)
		})
	}
}

func reflectZero(p fault.FaultProfile) bool {
	return p.ConnectDelay == "" && p.ResponseDelay == "" && p.LoginMode == "" && p.LoginFailCount == 0 &&
		p.DisconnectAt == "" && p.DisconnectAfter == 0 && p.MalformedFrame == "" && p.FaultMismatch == "" && len(p.PerOp) == 0
}
