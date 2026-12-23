// Command mock-rri-server is a standalone DENIC RRI TCP mock server for manual integration testing.
//
// It listens on 127.0.0.1:7701 by default, accepts any TCP client with no credential
// validation, and returns "RESULT: success" with an incrementing STID for LOGIN and all
// queries. The connection is closed after LOGOUT, mirroring the real DENIC server.
// Ctrl+C / SIGTERM triggers a graceful shutdown.
//
// Usage:
//
//	go run ./cmd/mock-rri-server
//	go run ./cmd/mock-rri-server -addr 0.0.0.0:7701
//
// Fault flags added in v1.5 (each flag overrides its environment variable, which in turn
// overrides the fault profile file):
//
//	flag               env var
//	-malformed-frame   RRI_MOCK_MALFORMED_FRAME  (length_overflow|length_huge|zero_length|short_header|truncate_close)
//	-split-writes      RRI_MOCK_SPLIT_WRITES     ("<bytes>[,<pause>]")
//	-rand-seed         RRI_MOCK_RAND_SEED        (unsigned integer; random and logged when unset)
//
// The RRI mock has no /faults endpoint.
//
// Subcommand:
//
//	mock-rri-server healthcheck [-target auto|epp|rri] [-addr host:port] [-timeout 3s]  exit 0 if a mock server answers, else 1
//
// The default listen address can also be set with the RRI_MOCK_ADDR environment
// variable (the Docker image sets it to 0.0.0.0:7701); -addr overrides it.
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/riftcell/epp-test/internal/healthprobe"
	"github.com/riftcell/epp-test/internal/rrisim"
	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/pkg/mock/rri"
)

var stidCounter atomic.Int64

const (
	envAddr      = "RRI_MOCK_ADDR"
	fallbackAddr = "127.0.0.1:7701"

	envMaxFrame = "RRI_MOCK_MAX_FRAME"

	envMalformedFrame = "RRI_MOCK_MALFORMED_FRAME"
	envSplitWrites    = "RRI_MOCK_SPLIT_WRITES"
	envRandSeed       = "RRI_MOCK_RAND_SEED"
)

// connSeq numbers connections that sent at least one byte; probes never take a number.
var connSeq atomic.Uint64

// envTrim returns the trimmed value of an environment variable.
func envTrim(key string) string { return strings.TrimSpace(os.Getenv(key)) }

// envTrimDefault returns the trimmed value of an environment variable, or def when blank.
func envTrimDefault(key, def string) string {
	if v := envTrim(key); v != "" {
		return v
	}
	return def
}

// parseSeed parses a decimal uint64 seed.
func parseSeed(v string) (uint64, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid rand seed %q: must be an unsigned 64-bit integer", v)
	}
	return n, nil
}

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

// loadFaultProfile loads a YAML fault profile and applies CLI flag overrides.
// Handles the connection, login, delay, disconnect, malformed-frame and split-writes
// overrides; fault_mismatch comes from the YAML profile or main's --fault-mismatch override. malformedFrame and splitWrites
// also come from environment variables (passed in as the flag defaults), so a non-empty
// value overrides the profile file. The profile is validated for RRI after overrides.
// Uses flag.Visit to detect explicitly-set flags only (RESEARCH.md Pitfall 3).
func loadFaultProfile(
	profilePath, connectDelay, loginMode string,
	loginFailCount int,
	responseDelay string,
	disconnectAfter int,
	malformedFrame, splitWrites string,
) (fault.FaultProfile, error) {
	profile, err := fault.LoadProfile(profilePath)
	if err != nil {
		return fault.FaultProfile{}, fmt.Errorf("load fault profile: %w", err)
	}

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
		}
	})

	if malformedFrame != "" {
		profile.MalformedFrame = malformedFrame
	}
	if splitWrites != "" {
		profile.SplitWrites = splitWrites
	}

	if err := profile.ParseDurations(); err != nil {
		return profile, err //nolint:wrapcheck // pkg/fault error is self-describing; wrapping adds no context
	}
	if err := profile.ValidateRRI(); err != nil {
		return profile, err //nolint:wrapcheck // pkg/fault error is self-describing; wrapping adds no context
	}
	return profile, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthprobe.Run(os.Args[2:], os.Stdout, os.Stderr, os.Getenv))
	}
	envLimit, err := defaultMaxFrame(envMaxFrame, rri.DefaultMaxFrame)
	if err != nil {
		log.Fatalf("mock-rri-server: %v", err)
	}
	addr := flag.String("addr", defaultListenAddr(envAddr, fallbackAddr), "TCP address to listen on (host:port); default from $RRI_MOCK_ADDR, else 127.0.0.1:7701")
	faultProfile := flag.String("fault-profile", "", "path to YAML fault profile (flags override YAML values)")
	connectDelay := flag.String("connect-delay", "", "sleep before first frame read (e.g. 2s, 500ms) [D-05]")
	loginMode := flag.String("login-mode", "", "login fault: always|flap|hang|disconnect [D-03]")
	loginFailCount := flag.Int("login-fail-count", 0, "login failures before allow in flap mode [D-03]")
	responseDelay := flag.String("response-delay", "", "global response delay (e.g. 100ms) [D-06]")
	disconnectAfter := flag.Int("disconnect-after", 0, "close after N operations, 0=disabled [D-04]")
	maxFrame := flag.Int("max-frame", envLimit, "maximum frame payload in bytes; larger frames are logged and the connection closed; default from $RRI_MOCK_MAX_FRAME, else 65536")
	malformedFrame := flag.String("malformed-frame", envTrim(envMalformedFrame), "corrupt the first response: length_overflow|length_huge|zero_length|short_header|truncate_close; default from $RRI_MOCK_MALFORMED_FRAME")
	splitWrites := flag.String("split-writes", envTrim(envSplitWrites), "write responses in pieces: <bytes>[,<pause>] (e.g. 8,10ms); default from $RRI_MOCK_SPLIT_WRITES")
	randSeed := flag.String("rand-seed", envTrim(envRandSeed), "seed for reproducible delay ranges; default from $RRI_MOCK_RAND_SEED, else random (logged)")
	mode := flag.String("mode", envTrimDefault(envMode, modeScripted), "server mode: scripted|stateful; default from $RRI_MOCK_MODE")
	profName := flag.String("profile", envTrim(envProfile), "stateful preset: generic|denic-test; default from $RRI_MOCK_PROFILE")
	seedFile := flag.String("seed-file", envTrim(envSeedFile), "stateful seed YAML file; default from $RRI_MOCK_SEED")
	seedYAML := flag.String("seed-yaml", envTrim(envSeedYAML), "stateful seed as inline YAML or base64; default from $RRI_MOCK_SEED_YAML")
	clockStart := flag.String("clock-start", envTrim(envClockStart), "stateful virtual clock start (RFC 3339); default from $RRI_MOCK_CLOCK_START, else now")
	clockMode := flag.String("clock", envTrimDefault(envClock, "frozen"), "stateful clock: frozen|running; default from $RRI_MOCK_CLOCK")
	redemption := flag.String("rgp-redemption", envTrim(envRedemption), "stateful redemption period (e.g. 24h); default from $RRI_MOCK_RGP_REDEMPTION, else 720h (preset denic-test: 24h)")
	failedWindow := flag.String("failed-window", envTrim(envFailedWindow), "stateful failed-domain window (e.g. 24h); default from $RRI_MOCK_FAILED_WINDOW, else 720h (preset denic-test: 24h)")
	failingNS := flag.String("failing-ns", envTrim(envFailingNS), "stateful comma list of nameservers that fail the delegation check; default from $RRI_MOCK_FAILING_NS")
	failingDomain := flag.String("failing-domain", envTrim(envFailingDomain), "stateful comma list of domains that fail the delegation check; default from $RRI_MOCK_FAILING_DOMAIN")
	var users userList
	flag.Var(&users, "user", "stateful login ID:MD5HEX (repeatable); default from $RRI_MOCK_USERS (comma list); none = open login")
	adminAddr := flag.String("admin-addr", envTrim(envAdminAddr), "stateful admin API address host:port; default from $RRI_MOCK_ADMIN_ADDR, else no admin listener")
	adminToken := flag.String("admin-token", envTrim(envAdminToken), "stateful admin API bearer token (prefer $RRI_MOCK_ADMIN_TOKEN over the flag)")
	faultMismatch := flag.String("fault-mismatch", envTrim(envFaultMismatch), "mismatch fault selector, e.g. domain:info, contact:check, domain:*, *; default from $RRI_MOCK_FAULT_MISMATCH")
	flag.Parse()

	if *mode != modeScripted && *mode != modeStateful {
		log.Printf("mock-rri-server: invalid --mode %q: want scripted or stateful", *mode)
		os.Exit(2)
	}

	var seed uint64
	seedRandom := *randSeed == ""
	if seedRandom {
		seed = rand.Uint64() //nolint:gosec // seed for fault delays, not security sensitive
	} else if seed, err = parseSeed(*randSeed); err != nil {
		log.Printf("mock-rri-server: %v", err)
		os.Exit(2)
	}

	if *maxFrame < 1 {
		log.Fatalf("mock-rri-server: -max-frame must be >= 1, got %d", *maxFrame)
	}

	profile, err := loadFaultProfile(
		*faultProfile,
		*connectDelay, *loginMode, *loginFailCount,
		*responseDelay, *disconnectAfter,
		*malformedFrame, *splitWrites,
	)
	if err != nil {
		log.Fatalf("mock-rri-server: %v", err)
	}
	if v := *faultMismatch; v != "" {
		profile.FaultMismatch = v
	}

	var statefulOpts statefulOptions
	if *mode == modeStateful {
		if len(users) == 0 {
			users = parseCSV(envTrim(envUsers))
		}
		isSet := func(name string) bool {
			set := false
			flag.Visit(func(f *flag.Flag) { set = set || f.Name == name })
			return set
		}
		statefulOpts, err = buildStatefulOptions(statefulInputs{
			profile: *profName, seedFile: *seedFile, seedYAML: *seedYAML,
			clockStart: *clockStart, clock: *clockMode,
			redemption: *redemption, failedWindow: *failedWindow,
			failingNS: *failingNS, failingDomain: *failingDomain,
			users: users, adminAddr: *adminAddr, adminToken: *adminToken, listenAddr: *addr,
		}, profile, *maxFrame, seed, isSet)
		if err != nil {
			log.Printf("mock-rri-server: %v", err)
			os.Exit(2)
		}
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("mock-rri-server: listen %s: %v", *addr, err)
	}
	defer ln.Close() //nolint:errcheck // best-effort close in defer; server shutdown, see CONVENTIONS.md §3

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("mock-rri-server listening on %s", *addr)
	log.Printf("mock-rri-server: max frame payload %d bytes", *maxFrame)
	unannounce, err := healthprobe.Announce("rri", ln.Addr().String())
	if err != nil {
		// Logged after the v1.4 startup lines so those stay byte-identical.
		log.Printf("mock-rri-server: warning: %v; healthcheck falls back to $RRI_MOCK_ADDR", err)
	}
	defer unannounce()
	if seedRandom {
		// Logged after the v1.4 startup lines so those stay byte-identical.
		log.Printf("mock-rri-server: rand seed %d", seed)
	}

	if *mode == modeStateful {
		code := serveStateful(ctx, ln, statefulOpts)
		if code != 0 {
			unannounce()
			stop()
			_ = ln.Close() //nolint:errcheck // exiting
			os.Exit(code)
		}
		return
	}
	warnStatefulOnly()

	go func() {
		<-ctx.Done()
		log.Printf("mock-rri-server: shutting down")
		ln.Close() //nolint:errcheck // best-effort close; unblocks Accept so the accept loop can exit
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("mock-rri-server: accept error: %v", err)
			continue
		}
		go handleConn(conn, profile, *maxFrame, seed)
	}
}

// handleConn serves one client. maxFrame bounds the payload of every inbound
// frame; a larger or malformed header is logged and the connection closed. seed drives
// reproducible delay ranges; the per-connection stream is numbered after the first byte.
func handleConn(conn net.Conn, profile fault.FaultProfile, maxFrame int, seed uint64) {
	defer conn.Close() //nolint:errcheck // best-effort close in defer; connection teardown on exit, see CONVENTIONS.md §3

	engine := fault.NewFaultEngine(profile, fault.WithFraming(fault.FramingRRI))

	// Step 1: Connect delay + pre-greeting disconnect (D-05, D-04).
	// For RRI, "pre-greeting" means disconnect before the first frame read.
	if action, _ := engine.OnConnect(conn); action == fault.ActionDisconnect { //nolint:errcheck // OnConnect never returns a non-nil error; conn parameter is unused in current impl
		return
	}

	if err := conn.SetDeadline(time.Now().Add(5 * time.Minute)); err != nil {
		log.Printf("mock-rri-server: SetDeadline: %v", err)
		return
	}

	// Step 2: "Post-greeting" disconnect for RRI means disconnect after accepting
	// the connection, before reading any frame (RRI has no greeting frame, D-04).
	if engine.AfterGreeting() == fault.ActionDisconnect {
		return
	}

	// A health probe connects and closes without a byte; it must not take a sequence number.
	br := bufio.NewReader(conn)
	if _, err := br.Peek(1); err != nil {
		return
	}
	engine.Reseed(seed, connSeq.Add(1))

	loggedIn := false

	for {
		frameBytes, err := rri.ReadRRIFrameLimit(br, maxFrame)
		if err != nil {
			if !isQuietReadError(err) {
				log.Printf("mock-rri-server: %s: closing connection: %v", conn.RemoteAddr(), err)
			}
			return
		}

		fields := rri.ParseKV(string(frameBytes))
		// ParseKV lowercases all keys; look up "action" in lowercase.
		action := strings.ToUpper(firstAction(fields))
		log.Printf("rri <- %q", action)

		switch action {
		case "LOGIN":
			if u := fields["user"]; len(u) > 0 {
				engine.SetLogin(u[0])
			}
			loginAction, _ := engine.OnLoginAttempt(conn) //nolint:errcheck // OnLoginAttempt never returns a non-nil error; conn parameter is unused in current impl
			switch loginAction {
			case fault.ActionHang:
				// Do not respond; block on next ReadRRIFrame.
				continue
			case fault.ActionDisconnect:
				return
			case fault.ActionDeny:
				n := stidCounter.Add(1)
				failResp := []byte(fmt.Sprintf("RESULT: failed\nSTID: %d\n", n))
				if err := writeFrame(conn, engine, failResp); err != nil {
					log.Printf("mock-rri-server: write LOGIN-deny: %v", err)
					return
				}
				continue
			default: // ActionAllow
				loggedIn = true
				if d := engine.LoginDelay(); d > 0 {
					time.Sleep(d)
				}
				if err := writeFrame(conn, engine, successResp()); err != nil {
					log.Printf("mock-rri-server: write LOGIN response: %v", err)
					return
				}
			}

		case "LOGOUT":
			if err := writeFrame(conn, engine, successResp()); err != nil {
				log.Printf("mock-rri-server: write LOGOUT response: %v", err)
			}
			// Real DENIC closes after LOGOUT; go-rriclient waits for EOF.
			return

		default:
			_ = loggedIn // state tracked but not enforced — any query succeeds

			// Apply fault engine for non-LOGIN, non-LOGOUT ops (D-04, D-06).
			// opType is the full raw KV frame string for per-op substring matching (D-02).
			// With a mismatch selector set, commands are classified so selectors like
			// "domain:info" match; unset keeps the v1.4 raw-frame path unchanged.
			var opAction fault.FaultAction
			var delay time.Duration
			if profile.FaultMismatch != "" {
				opAction, delay = engine.OnCommand(rrisim.ClassifyCommand(fields), string(frameBytes))
			} else {
				opAction, delay = engine.OnOperation(string(frameBytes))
			}
			if delay > 0 {
				time.Sleep(delay)
			}
			if opAction == fault.ActionDisconnect {
				return
			}
			// ActionMismatch (v1.5 extension, only with fault_mismatch / --fault-mismatch):
			// CHECK and INFO responses get a mismatching name appended.
			body := successResp()
			if opAction == fault.ActionMismatch {
				body = rri.MismatchScripted(fields, body, true)
			}

			// Malformed frames are written by ApplyResponseFault itself (RRI framing never
			// rewrites the body); after one the connection is done.
			out, act := engine.ApplyResponseFault(conn, body)
			if act == fault.ActionDisconnect {
				return
			}
			if err := writeFrame(conn, engine, out); err != nil {
				log.Printf("mock-rri-server: write response: %v", err)
				return
			}
		}
	}
}

// writeFrame writes one RRI frame (4-byte payload length, then payload). With split_writes
// configured the assembled frame goes out in pieces; otherwise the bytes are those of
// the standard RRI frame writer, unchanged from v1.4.
func writeFrame(conn net.Conn, engine *fault.FaultEngine, body []byte) error {
	spec, ok := engine.SplitSpec()
	if !ok {
		return rri.WriteRRIFrame(conn, body) //nolint:wrapcheck // callers log the write error with context
	}
	buf := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(body))) //nolint:gosec // body is a small generated response
	copy(buf[4:], body)
	return fault.SplitWrite(conn, buf, spec) //nolint:wrapcheck // callers log the write error with context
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

// successResp builds a KV-format RRI success response with a unique STID.
// Responses never echo request values, so no escaping is needed here.
// Format matches pkg/mock/rri buildSuccessResponse: RESULT and STID keys.
func successResp() []byte {
	n := stidCounter.Add(1)
	return []byte(fmt.Sprintf("RESULT: success\nSTID: %d\n", n))
}

// firstAction returns the first value for the "action" key from a ParseKV result map.
// ParseKV lowercases all keys, so the lookup key must be lowercase.
func firstAction(fields map[string][]string) string {
	vals := fields["action"]
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}
