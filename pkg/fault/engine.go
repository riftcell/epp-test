package fault

import (
	"encoding/binary"
	"math/rand/v2"
	"net"
	"time"
)

// FaultEngine holds per-connection mutable state for fault simulation.
// Create one per handleConn goroutine via NewFaultEngine. Not safe for concurrent use.
type FaultEngine struct {
	profile       FaultProfile
	loginAttempts int
	opCount       int
	faultFired    bool
	clID          string
	rng           *rand.Rand
	// pendingKind is the malformed_frame of the per-op rule matched by the latest OnCommand.
	pendingKind string
	framing     Framing
}

// EngineOption configures a FaultEngine.
type EngineOption func(*FaultEngine)

// WithSeed makes delay draws reproducible: the same (seed, connSeq) yields the same sequence.
func WithSeed(seed, connSeq uint64) EngineOption {
	return func(e *FaultEngine) { e.rng = rand.New(rand.NewPCG(seed, connSeq)) }
}

// Reseed replaces the delay RNG with the stream for (seed, connSeq), as WithSeed does at
// construction. Use it when the connection number is only known after the engine exists.
func (e *FaultEngine) Reseed(seed, connSeq uint64) {
	e.rng = rand.New(rand.NewPCG(seed, connSeq))
}

// NewFaultEngine returns a per-connection FaultEngine.
// profile.ParseDurations() must have been called before this.
func NewFaultEngine(profile FaultProfile, opts ...EngineOption) *FaultEngine {
	e := &FaultEngine{profile: profile, rng: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))}
	for _, o := range opts {
		o(e)
	}
	return e
}

// SetLogin records the clID of the authenticated session for logins scoping.
func (e *FaultEngine) SetLogin(clID string) { e.clID = clID }

// loginMatches reports whether the current login is covered by list. An empty list covers
// everyone; a non-empty list covers only a known, listed clID.
func (e *FaultEngine) loginMatches(list []string) bool {
	if len(list) == 0 {
		return true
	}
	if e.clID == "" {
		return false
	}
	for _, l := range list {
		if l == e.clID {
			return true
		}
	}
	return false
}

// LoginDelay returns the delay to apply before the login response (login_delay), or 0 when the
// profile is scoped to other logins.
func (e *FaultEngine) LoginDelay() time.Duration {
	if !e.loginMatches(e.profile.Logins) {
		return 0
	}
	return e.profile.loginDelay.Draw(e.rng)
}

// OnConnect applies connect_delay and handles pre-greeting disconnect.
// Sleeps for connect_delay if configured, then returns ActionDisconnect if
// DisconnectAt is "pre-greeting", otherwise ActionAllow.
// The conn parameter is accepted for interface consistency but is not written to.
func (e *FaultEngine) OnConnect(_ net.Conn) (FaultAction, error) {
	if e.profile.connectDelay > 0 {
		time.Sleep(e.profile.connectDelay)
	}
	if e.profile.DisconnectAt == "pre-greeting" {
		return ActionDisconnect, nil
	}
	return ActionAllow, nil
}

// AfterGreeting returns ActionDisconnect if DisconnectAt is "post-greeting",
// otherwise ActionAllow. Call this immediately after the greeting frame is sent.
func (e *FaultEngine) AfterGreeting() FaultAction {
	if e.profile.DisconnectAt == "post-greeting" {
		return ActionDisconnect
	}
	return ActionAllow
}

// OnLoginAttempt applies login_mode logic and increments the internal login counter.
// Returns ActionAllow, ActionDeny, ActionHang, or ActionDisconnect depending on the
// configured mode and how many attempts have been made (for flap mode).
// The conn parameter is accepted for interface consistency but is not written to.
func (e *FaultEngine) OnLoginAttempt(_ net.Conn) (FaultAction, error) {
	e.loginAttempts++
	if !e.loginMatches(e.profile.Logins) {
		return ActionAllow, nil
	}
	switch e.profile.LoginMode {
	case "always":
		return ActionDeny, nil
	case "flap":
		if e.loginAttempts <= e.profile.LoginFailCount {
			return ActionDeny, nil
		}
		return ActionAllow, nil
	case "hang":
		return ActionHang, nil
	case "disconnect":
		return ActionDisconnect, nil
	default:
		return ActionAllow, nil
	}
}

// OnOperation is OnCommand with no classified name: every rule uses raw-substring matching.
// Kept for callers without a classifier (the RRI mock).
func (e *FaultEngine) OnOperation(raw string) (FaultAction, time.Duration) {
	return e.OnCommand("", raw)
}

// OnCommand increments the operation counter and evaluates disconnect-after-N, per-op
// rules and the global mismatch field. name is the normalised command name from the
// caller's classifier (e.g. "domain:create", "poll") or "" when the frame was not
// classified; raw is the full frame text. Each rule's Match and FaultMismatch are matched
// against name when it is a recognised command-name pattern ("domain:create", "domain:*",
// "*:create", "*"), otherwise against raw with strings.Contains (v1.2.x behaviour).
// Returns the FaultAction and the total delay the caller should sleep before writing the
// response (global + per-op stacked per D-06). OnCommand does not sleep.
func (e *FaultEngine) OnCommand(name, raw string) (FaultAction, time.Duration) {
	e.opCount++
	e.pendingKind = ""
	scoped := e.loginMatches(e.profile.Logins)

	// D-04: disconnect after N successful operations. opCount > DisconnectAfter means
	// ops 1..N succeed and op N+1 triggers disconnect.
	if scoped && e.profile.DisconnectAfter > 0 && e.opCount > e.profile.DisconnectAfter {
		return ActionDisconnect, 0
	}

	var totalDelay time.Duration
	if scoped {
		totalDelay = e.profile.responseSpec.Draw(e.rng)
	}

	// D-02: per-op rules; first matching rule wins. A rule scoped to other logins is skipped.
	for _, rule := range e.profile.PerOp {
		if !ruleMatches(rule.Match, name, raw) || !e.loginMatches(rule.Logins) {
			continue
		}
		if rule.Disconnect {
			return ActionDisconnect, 0
		}
		totalDelay += rule.delaySpec.Draw(e.rng)
		e.pendingKind = rule.MalformedFrame
		if rule.Mismatch {
			return ActionMismatch, totalDelay
		}
		// Rule matched but only added delay (and possibly ResultCode); stop scanning.
		return ActionAllow, totalDelay
	}

	// D-08: global mismatch field, applied when no per-op rule matched.
	if scoped && ruleMatches(e.profile.FaultMismatch, name, raw) {
		return ActionMismatch, totalDelay
	}

	return ActionAllow, totalDelay
}

// ApplyResponseFault optionally corrupts the response before the caller writes it.
// For "length_overflow": writes a deliberately overclaimed header + body directly to conn
// and returns (nil, ActionDisconnect) — the caller must return from handleConn.
// For "invalid_xml" and "garbage": returns the corrupted body with ActionAllow so the
// caller can use frame.WriteFrame as normal.
// Only fires once per connection (faultFired guard per D-07); subsequent calls pass through.
// Mismatch is NOT handled here — it is signalled by OnOperation returning ActionMismatch.
func (e *FaultEngine) ApplyResponseFault(conn net.Conn, responseBody []byte) ([]byte, FaultAction) {
	kind := e.pendingKind
	e.pendingKind = ""
	global := false
	if kind == "" {
		if e.faultFired || !e.loginMatches(e.profile.Logins) {
			return responseBody, ActionAllow
		}
		kind = e.profile.MalformedFrame
		global = true
	}
	if kind == "" {
		return responseBody, ActionAllow
	}
	fire := func() {
		if global {
			e.faultFired = true
		}
	}

	if e.framing == FramingRRI || (kind != "length_overflow" && kind != "invalid_xml" && kind != "garbage") {
		wire, ok := BuildMalformed(kind, e.framing, responseBody)
		if !ok {
			return responseBody, ActionAllow
		}
		fire()
		if _, err := conn.Write(wire); err != nil {
			return nil, ActionDisconnect
		}
		return nil, ActionDisconnect
	}

	switch kind {
	case "length_overflow":
		// Write a header claiming len(body)+4+100 total bytes but send only len(body)+4
		// total. The client's ReadFrame will call io.ReadFull for len(body)+100 bytes
		// and block waiting for the 100 bytes that never arrive.
		fire()
		claimedTotal := uint32(len(responseBody) + 4 + 100)
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], claimedTotal)
		if _, err := conn.Write(hdr[:]); err != nil {
			return nil, ActionDisconnect
		}
		if _, err := conn.Write(responseBody); err != nil {
			return nil, ActionDisconnect
		}
		return nil, ActionDisconnect

	case "invalid_xml":
		fire()
		return []byte(`<?xml version="1.0"?><not valid xml<<<`), ActionAllow

	case "garbage":
		fire()
		return []byte{0xFF, 0xFE, 0x00, 0x01, 0xDE, 0xAD, 0xBE, 0xEF}, ActionAllow

	default:
		return responseBody, ActionAllow
	}
}
