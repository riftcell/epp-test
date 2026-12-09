// Command mock-epp-server is a standalone EPP TLS mock server for manual integration testing.
//
// It listens on 127.0.0.1:7700 by default, accepts any TLS client (no client-cert
// requirement), sends an EPP greeting on connect, and responds to all standard EPP
// commands with always-success 1000 responses. domain:check returns all names as
// available. Ctrl+C / SIGTERM triggers a graceful shutdown.
//
// Usage:
//
//	go run ./cmd/mock-epp-server
//	go run ./cmd/mock-epp-server -addr 0.0.0.0:7700
//	go run ./cmd/mock-epp-server -addr 0.0.0.0:7700 -san mock-epp
//
// The default listen address can also be set with the EPP_MOCK_ADDR environment
// variable (the Docker image sets it to 0.0.0.0:7700); -addr overrides it.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"math/big"
	"net"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

var svTRIDCounter atomic.Int64

const (
	envAddr      = "EPP_MOCK_ADDR"
	fallbackAddr = "127.0.0.1:7700"

	envMaxFrame = "EPP_MOCK_MAX_FRAME"
)

// defaultMaxFrame returns the frame payload limit from envKey, or fallback when
// the variable is unset or blank. An invalid value is an error rather than a
// silent fallback: a misconfigured limit should fail fast, not run unbounded.
func defaultMaxFrame(envKey string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(envKey))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > math.MaxInt32 {
		return 0, fmt.Errorf("invalid %s=%q: must be an integer between 1 and %d", envKey, v, math.MaxInt32)
	}
	return n, nil
}

// defaultListenAddr returns the trimmed value of envKey when set and non-empty,
// otherwise fallback. The env var only sets the -addr flag default, so an explicit
// -addr still wins. The Docker image sets it to 0.0.0.0 so that passing only fault
// flags does not silently bind container loopback.
func defaultListenAddr(envKey, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		return v
	}
	return fallback
}

// EPP command elements may carry any namespace prefix (<login>, <epp:login>, ...),
// so match on the local name rather than a literal tag.
var (
	helloRe  = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?hello[\s/>]`)
	loginRe  = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?login[\s/>]`)
	logoutRe = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?logout[\s/>]`)
	clTRIDRe = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?clTRID>([^<]*)</`)
)

// loadFaultProfile loads a YAML fault profile from profilePath (if non-empty),
// then applies any CLI flags that were explicitly set on the command line.
//
// CRITICAL: Use flag.Visit (not flag.VisitAll). flag.Visit calls the function only
// for flags that were explicitly provided on the command line. flag.VisitAll also
// visits flags with default values, which would incorrectly override YAML settings
// with empty strings when the flag was not set (RESEARCH.md Pitfall 3).
func loadFaultProfile(
	profilePath,
	connectDelay, loginMode string,
	loginFailCount int,
	responseDelay string,
	disconnectAfter int,
	malformedFrame, faultMismatch string,
) (fault.FaultProfile, error) {
	profile, err := fault.LoadProfile(profilePath)
	if err != nil {
		return fault.FaultProfile{}, fmt.Errorf("load fault profile: %w", err)
	}

	// Override YAML with any CLI flags that were explicitly set.
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "connect-delay":
			profile.ConnectDelay = connectDelay
		case "login-mode":
			profile.LoginMode = loginMode
		case "login-fail-count":
			profile.LoginFailCount = loginFailCount
		case "response-delay":
			profile.ResponseDelay = responseDelay
		case "disconnect-after":
			profile.DisconnectAfter = disconnectAfter
		case "malformed-frame":
			profile.MalformedFrame = malformedFrame
		case "fault-mismatch":
			profile.FaultMismatch = faultMismatch
		}
	})

	// ParseDurations is called here (after overrides) not in LoadProfile.
	// This is the single call that resolves all duration strings to time.Duration.
	return profile, profile.ParseDurations() //nolint:wrapcheck // pkg/fault error is self-describing; wrapping adds no context
}

func main() {
	envLimit, err := defaultMaxFrame(envMaxFrame, frame.DefaultMaxFrame)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}
	addr := flag.String("addr", defaultListenAddr(envAddr, fallbackAddr), "TCP address to listen on (host:port); default from $EPP_MOCK_ADDR, else 127.0.0.1:7700")
	faultProfile := flag.String("fault-profile", "", "path to YAML fault profile (flags override YAML values)")
	connectDelay := flag.String("connect-delay", "", "sleep before TLS greeting (e.g. 2s, 500ms) [D-05]")
	loginMode := flag.String("login-mode", "", "login fault: always|flap|hang|disconnect [D-03]")
	loginFailCount := flag.Int("login-fail-count", 0, "login failures before allow in flap mode [D-03]")
	responseDelay := flag.String("response-delay", "", "global response delay (e.g. 100ms) [D-06]")
	disconnectAfter := flag.Int("disconnect-after", 0, "close after N operations, 0=disabled [D-04]")
	malformedFrame := flag.String("malformed-frame", "", "length_overflow|invalid_xml|garbage [D-07]")
	faultMismatch := flag.String("fault-mismatch", "", "op substring for mismatch response (e.g. domain:create) [D-08]")
	maxFrame := flag.Int("max-frame", envLimit, "maximum frame payload in bytes; larger frames are logged and the connection closed; default from $EPP_MOCK_MAX_FRAME, else 1048576")
	san := flag.String("san", "", "comma-separated extra cert SANs (hostnames or IPs), e.g. a Docker Compose service name")
	flag.Parse()

	if *maxFrame < 1 {
		log.Fatalf("mock-epp-server: -max-frame must be >= 1, got %d", *maxFrame)
	}

	profile, err := loadFaultProfile(
		*faultProfile,
		*connectDelay, *loginMode, *loginFailCount,
		*responseDelay, *disconnectAfter,
		*malformedFrame, *faultMismatch,
	)
	if err != nil {
		log.Fatalf("mock-epp-server: %v", err)
	}

	cert, err := genSelfSignedCert(splitSANs(*san))
	if err != nil {
		log.Fatalf("mock-epp-server: generate cert: %v", err)
	}

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		// No ClientAuth — any EPP client can connect without credentials.
	}

	ln, err := tls.Listen("tcp", *addr, tlsCfg)
	if err != nil {
		log.Fatalf("mock-epp-server: listen %s: %v", *addr, err)
	}
	defer ln.Close() //nolint:errcheck // best-effort close in defer; server shutdown, see CONVENTIONS.md §3

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("mock-epp-server listening on %s (TLS, no client auth)", *addr)
	log.Printf("mock-epp-server: max frame payload %d bytes", *maxFrame)

	go func() {
		<-ctx.Done()
		log.Printf("mock-epp-server: shutting down")
		ln.Close() //nolint:errcheck // best-effort close; unblocks Accept so the accept loop can exit
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("mock-epp-server: accept error: %v", err)
			continue
		}
		go handleConn(conn, profile, *maxFrame)
	}
}

// splitSANs parses the -san flag value into a list of non-empty entries.
func splitSANs(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// genSelfSignedCert generates a self-signed ECDSA P-256 server certificate.
// SANs include 127.0.0.1 (IP) and localhost (DNS) so that TLS clients can
// verify the cert when connecting via either address. extraSANs adds further
// entries (IPs or DNS names), e.g. the service name when running in Docker Compose.
func genSelfSignedCert(extraSANs []string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate key: %w", err)
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Mock EPP Server"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
		// Self-signed: IsCA allows signing its own cert directly.
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	for _, s := range extraSANs {
		if ip := net.ParseIP(s); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, s)
		}
	}

	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create certificate: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("marshal private key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("build tls.Certificate: %w", err)
	}
	return tlsCert, nil
}

// handleConn serves one client. maxFrame bounds the payload of every inbound
// frame; a larger or malformed header is logged and the connection closed.
func handleConn(conn net.Conn, profile fault.FaultProfile, maxFrame int) {
	defer conn.Close() //nolint:errcheck // best-effort close in defer; connection teardown on exit, see CONVENTIONS.md §3

	engine := fault.NewFaultEngine(profile)

	// Step 1: Connect delay + pre-greeting disconnect (D-05, D-04).
	if action, _ := engine.OnConnect(conn); action == fault.ActionDisconnect { //nolint:errcheck // OnConnect never returns a non-nil error; conn parameter is unused in current impl
		return
	}

	if err := conn.SetDeadline(time.Now().Add(5 * time.Minute)); err != nil {
		log.Printf("mock-epp-server: SetDeadline: %v", err)
		return
	}

	// Step 2: Send EPP greeting — server always speaks first (RFC 5730 §2).
	if err := frame.WriteFrame(conn, greeting()); err != nil {
		log.Printf("mock-epp-server: write greeting: %v", err)
		return
	}

	// Step 3: Post-greeting disconnect (D-04).
	if engine.AfterGreeting() == fault.ActionDisconnect {
		return
	}

	// Dispatch table for non-login, non-logout operations.
	type handler struct {
		needle  string
		match   func(xmlStr string) bool
		builder func(xmlStr string) []byte
	}
	contains := func(needle string) func(string) bool {
		return func(s string) bool { return strings.Contains(s, needle) }
	}
	handlers := []handler{
		{"hello", helloRe.MatchString, func(_ string) []byte { return greeting() }},
		{"domain:check", contains("domain:check"), func(s string) []byte { return domainCheckResp(s) }},
		{"domain:", contains("domain:"), func(s string) []byte { return resp1000(echoCltrid(s)) }},
		{"contact:", contains("contact:"), func(s string) []byte { return resp1000(echoCltrid(s)) }},
		{"host:", contains("host:"), func(s string) []byte { return resp1000(echoCltrid(s)) }},
	}

	for {
		body, err := frame.ReadFrameLimit(conn, maxFrame)
		if err != nil {
			if !isQuietReadError(err) {
				log.Printf("mock-epp-server: %s: closing connection: %v", conn.RemoteAddr(), err)
			}
			return
		}
		xmlStr := string(body)

		// Login frame: fault-aware path (D-03).
		if loginRe.MatchString(xmlStr) {
			log.Printf("epp <- login")
			action, _ := engine.OnLoginAttempt(conn) //nolint:errcheck // OnLoginAttempt never returns a non-nil error; conn parameter is unused in current impl
			switch action {
			case fault.ActionHang:
				// Do not respond; block on next ReadFrame.
				// The client's read deadline governs when the hang ends.
				continue
			case fault.ActionDisconnect:
				return
			case fault.ActionDeny:
				resp := buildResp(2200, "Authentication error; server closing connection", echoCltrid(xmlStr))
				if err := frame.WriteFrame(conn, resp); err != nil {
					log.Printf("mock-epp-server: write login-deny: %v", err)
					return
				}
				continue
			default: // ActionAllow
				if err := frame.WriteFrame(conn, resp1000(echoCltrid(xmlStr))); err != nil {
					log.Printf("mock-epp-server: write login-ok: %v", err)
					return
				}
				continue
			}
		}

		// Logout: respond with 1500 and close (EPP server ends session per RFC 5730).
		if logoutRe.MatchString(xmlStr) {
			log.Printf("epp <- logout")
			if err := frame.WriteFrame(conn, resp1500(echoCltrid(xmlStr))); err != nil {
				log.Printf("mock-epp-server: write logout: %v", err)
			}
			return
		}

		// All other operations: fault engine (D-02, D-04, D-06, D-07, D-08).
		opAction, delay := engine.OnOperation(xmlStr)
		if delay > 0 {
			time.Sleep(delay)
		}
		if opAction == fault.ActionDisconnect {
			return
		}

		// Build response body.
		var respBytes []byte
		if opAction == fault.ActionMismatch {
			// Mismatch: respond with sentinel wrong resource name (D-08).
			// pkg/fault does not know EPP XML; mismatch builders live here in cmd/.
			switch {
			case strings.Contains(xmlStr, "domain:create"):
				log.Printf("epp <- domain:create (mismatch)")
				respBytes = domainMismatchCreDataResp(echoCltrid(xmlStr))
			case strings.Contains(xmlStr, "contact:create"):
				log.Printf("epp <- contact:create (mismatch)")
				respBytes = contactMismatchCreDataResp(echoCltrid(xmlStr))
			default:
				// No mismatch template for this op; fall through to normal response.
				respBytes = resp1000(echoCltrid(xmlStr))
			}
		} else {
			matched := false
			for _, h := range handlers {
				if h.match(xmlStr) {
					log.Printf("epp <- %s", h.needle)
					respBytes = h.builder(xmlStr)
					matched = true
					break
				}
			}
			if !matched {
				log.Printf("epp <- unknown command")
				respBytes = resp2000()
			}
		}

		// Apply malformed frame fault to first non-login response (D-07, EPP-only).
		// For length_overflow: ApplyResponseFault writes directly to conn and returns
		//   (nil, ActionDisconnect). Do not call frame.WriteFrame in that case.
		// For invalid_xml/garbage: returns (corruptedBody, ActionAllow). Call WriteFrame.
		// For no fault / faultFired: returns (respBytes, ActionAllow). Call WriteFrame.
		respBytes, writeAction := engine.ApplyResponseFault(conn, respBytes)
		if writeAction == fault.ActionDisconnect {
			return
		}
		if err := frame.WriteFrame(conn, respBytes); err != nil {
			log.Printf("mock-epp-server: write response: %v", err)
			return
		}
	}
}

// isQuietReadError reports whether a frame read error is an ordinary
// disconnect or timeout that should not be logged.
func isQuietReadError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// xmlText makes raw request text safe to embed as XML character data.
//
// Request values arrive as raw XML text and may already hold entity references
// such as &amp;. Decoding first keeps &amp; as &amp; instead of &amp;amp;;
// xml.EscapeText then escapes <, >, &, quotes and \t\n\r. Plain identifiers
// pass through byte-identical. Text that is not valid XML character data is
// escaped as-is.
func xmlText(raw string) string {
	text := raw
	dec := xml.NewDecoder(strings.NewReader("<v>" + raw + "</v>"))
	dec.Strict = true
	var sb strings.Builder
	ok := true
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			ok = false
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 1 {
				ok = false
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			sb.Write(t)
		}
		if !ok {
			break
		}
	}
	if ok {
		text = sb.String()
	}
	var out strings.Builder
	if err := xml.EscapeText(&out, []byte(text)); err != nil {
		return ""
	}
	return out.String()
}

// clTRIDElem renders the clTRID element, or "" when clTRID is empty.
func clTRIDElem(clTRID string) string {
	if clTRID == "" {
		return ""
	}
	return "<clTRID>" + xmlText(clTRID) + "</clTRID>"
}

// greeting returns a minimal but well-formed EPP greeting frame body.
func greeting() []byte {
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<greeting>`+
			`<svID>Mock EPP Server</svID>`+
			`<svDate>%s</svDate>`+
			`<svcMenu>`+
			`<version>1.0</version>`+
			`<lang>en</lang>`+
			`<objURI>urn:ietf:params:xml:ns:domain-1.0</objURI>`+
			`<objURI>urn:ietf:params:xml:ns:contact-1.0</objURI>`+
			`<objURI>urn:ietf:params:xml:ns:host-1.0</objURI>`+
			`</svcMenu>`+
			`</greeting>`+
			`</epp>`,
		time.Now().UTC().Format(time.RFC3339),
	))
}

// echoCltrid extracts the clTRID value from an EPP XML request.
// Returns an empty string if no clTRID is present.
func echoCltrid(xmlStr string) string {
	if m := clTRIDRe.FindStringSubmatch(xmlStr); m != nil {
		return m[1]
	}
	return ""
}

// resp1000 returns an EPP result 1000 (command completed successfully) frame body.
func resp1000(clTRID string) []byte {
	return buildResp(1000, "Command completed successfully", clTRID)
}

// resp1500 returns an EPP result 1500 (ending session) frame body.
func resp1500(clTRID string) []byte {
	return buildResp(1500, "Command completed successfully; ending session", clTRID)
}

// resp2000 returns an EPP result 2000 (unknown command) frame body.
func resp2000() []byte {
	return buildResp(2000, "Unknown command", "")
}

// buildResp constructs a standard EPP response envelope.
func buildResp(code int, msg, clTRID string) []byte {
	n := svTRIDCounter.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="%d"><msg>%s</msg></result>`+
			`<trID>%s<svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		code, msg, clTRIDElem(clTRID), n,
	))
}

// domainMismatchCreDataResp returns a domain:creData response with sentinel name
// "mismatch-sentinel.example" instead of the requested domain (D-08).
func domainMismatchCreDataResp(clTRID string) []byte {
	n := svTRIDCounter.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="1000"><msg>Command completed successfully</msg></result>`+
			`<resData>`+
			`<domain:creData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`+
			`<domain:name>mismatch-sentinel.example</domain:name>`+
			`<domain:crDate>%s</domain:crDate>`+
			`<domain:exDate>%s</domain:exDate>`+
			`</domain:creData>`+
			`</resData>`+
			`<trID>%s<svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		time.Now().UTC().Format(time.RFC3339),
		time.Now().Add(365*24*time.Hour).UTC().Format(time.RFC3339),
		clTRIDElem(clTRID), n,
	))
}

// contactMismatchCreDataResp returns a contact:creData response with sentinel ID
// "MISMATCH-C" instead of the requested contact ID (D-08).
func contactMismatchCreDataResp(clTRID string) []byte {
	n := svTRIDCounter.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="1000"><msg>Command completed successfully</msg></result>`+
			`<resData>`+
			`<contact:creData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0">`+
			`<contact:id>MISMATCH-C</contact:id>`+
			`<contact:crDate>%s</contact:crDate>`+
			`</contact:creData>`+
			`</resData>`+
			`<trID>%s<svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		time.Now().UTC().Format(time.RFC3339),
		clTRIDElem(clTRID), n,
	))
}

// domainCheckResp builds a domain:chkData response with all queried names marked available.
// It parses domain names from the request using a simple string scan.
func domainCheckResp(xmlStr string) []byte {
	names := extractDomainNames(xmlStr)
	if len(names) == 0 {
		names = []string{"example.com"}
	}

	var cdItems strings.Builder
	for _, name := range names {
		fmt.Fprintf(&cdItems,
			`<domain:cd><domain:name avail="1">%s</domain:name></domain:cd>`,
			xmlText(name),
		)
	}

	n := svTRIDCounter.Add(1)
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`+
			`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0">`+
			`<response>`+
			`<result code="1000"><msg>Command completed successfully</msg></result>`+
			`<resData>`+
			`<domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`+
			`%s`+
			`</domain:chkData>`+
			`</resData>`+
			`<trID><svTRID>mock-%d</svTRID></trID>`+
			`</response>`+
			`</epp>`,
		cdItems.String(), n,
	))
}

// extractDomainNames scans xmlStr for <domain:name ...>NAME</domain:name> patterns.
// It returns all names found, without duplicates.
func extractDomainNames(xmlStr string) []string {
	const closeTag = "</domain:name>"
	var names []string
	seen := make(map[string]bool)

	rest := xmlStr
	for {
		// Find the closing tag first to locate the name.
		endIdx := strings.Index(rest, closeTag)
		if endIdx == -1 {
			break
		}
		// Find the start of the element (opening > before the name).
		segment := rest[:endIdx]
		openIdx := strings.LastIndex(segment, ">")
		if openIdx == -1 {
			rest = rest[endIdx+len(closeTag):]
			continue
		}
		name := strings.TrimSpace(segment[openIdx+1:])
		if name != "" && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
		rest = rest[endIdx+len(closeTag):]
	}
	return names
}
