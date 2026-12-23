package rri

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/rrisim"
	"github.com/riftcell/epp-test/internal/rrisim/rrimetrics"
	"github.com/riftcell/epp-test/internal/rrisim/seed"
	"github.com/riftcell/epp-test/pkg/fault"
)

// statefulIdleTimeout is the per-connection idle deadline, matching the scripted binary.
const statefulIdleTimeout = 5 * time.Minute

// StatefulConfig configures a Stateful server. The behaviour is documentation-based, not OT&E-verified.
type StatefulConfig struct {
	Preset                   string        // "", "generic", "denic-test"
	ClockStart               time.Time     // zero = now (UTC, second precision)
	RunningClock             bool          // clock advances with wall time
	Redemption, FailedWindow time.Duration // 0 = preset or default
	FailingNameservers       []string
	FailingDomains           []string
	Users                    map[string]string // regacc -> md5 hex of the password; empty = open login
	SeedYAML                 []byte
	FaultProfile             fault.FaultProfile
	MaxFrame                 int    // 0 = DefaultMaxFrame
	RandSeed                 uint64 // seed for reproducible fault delay ranges
	Logf                     func(format string, args ...any)
}

// Stateful is the stateful RRI server: a registry behind a TCP listener with the scripted server's fault engine,
// frame cap and idle timeout.
type Stateful struct {
	reg     *rrisim.Registry
	cfg     StatefulConfig
	clock   *simtime.Clock
	logf    func(format string, args ...any)
	connSeq atomic.Uint64
	metrics *rrimetrics.Metrics

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

// NewStateful builds the registry from cfg. A bad preset or seed returns an error.
func NewStateful(cfg StatefulConfig) (*Stateful, error) {
	logf := cfg.Logf
	if logf == nil {
		logf = log.Printf
	}
	if cfg.MaxFrame == 0 {
		cfg.MaxFrame = DefaultMaxFrame
	}
	if cfg.MaxFrame < 1 {
		return nil, fmt.Errorf("max frame must be >= 1, got %d", cfg.MaxFrame)
	}
	if err := cfg.FaultProfile.ParseDurations(); err != nil {
		return nil, err //nolint:wrapcheck // pkg/fault error is self-describing
	}
	if err := cfg.FaultProfile.ValidateRRI(); err != nil {
		return nil, err //nolint:wrapcheck // pkg/fault error is self-describing
	}
	start := cfg.ClockStart
	if start.IsZero() {
		start = time.Now().UTC().Truncate(time.Second)
	}
	var clock *simtime.Clock
	if cfg.RunningClock {
		clock = simtime.NewRunning(start, time.Now)
	} else {
		clock = simtime.New(start)
	}
	rc := rrisim.Config{
		Clock:      clock,
		Redemption: cfg.Redemption, FailedWindow: cfg.FailedWindow,
		Policy: rrisim.Policy{FailingNameservers: cfg.FailingNameservers, FailingDomains: cfg.FailingDomains},
		Users:  cfg.Users,
	}
	rc, err := rrisim.ApplyPreset(rc, cfg.Preset, rrisim.Explicit{Redemption: cfg.Redemption != 0, FailedWindow: cfg.FailedWindow != 0})
	if err != nil {
		return nil, err //nolint:wrapcheck // self-describing
	}
	s := &Stateful{reg: rrisim.New(rc), cfg: cfg, clock: clock, logf: logf, conns: map[net.Conn]struct{}{}, metrics: rrimetrics.New("dev")}
	if len(cfg.SeedYAML) > 0 {
		sd, err := seed.Parse("seed", cfg.SeedYAML)
		if err != nil {
			return nil, fmt.Errorf("seed: %w", err)
		}
		if err := s.reg.LoadSeed(sd); err != nil {
			return nil, fmt.Errorf("seed: %w", err)
		}
	}
	return s, nil
}

// Serve accepts connections on ln until ctx is cancelled or ln is closed; it closes ln and all live connections
// before returning. It returns nil on a normal close.
func (s *Stateful) Serve(ctx context.Context, ln net.Listener) error {
	var wg sync.WaitGroup
	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
		case <-stopped:
		}
		_ = ln.Close() //nolint:errcheck // best-effort close unblocks Accept
		s.closeConns()
	}()
	defer func() {
		close(stopped)
		wg.Wait()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			s.logf("mock-rri: accept error: %v", err)
			return fmt.Errorf("accept: %w", err)
		}
		if !s.track(conn) {
			_ = conn.Close() //nolint:errcheck // shutting down
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer s.untrack(conn)
			s.serveConn(conn)
		}()
	}
}

func (s *Stateful) track(c net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		return false
	}
	s.conns[c] = struct{}{}
	return true
}

func (s *Stateful) untrack(c net.Conn) {
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

func (s *Stateful) closeConns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Close() //nolint:errcheck // best-effort shutdown close
	}
}

// Reset restores the seed baseline (empty when none) and the clock.
func (s *Stateful) Reset() error { return s.reg.Reset() } //nolint:wrapcheck // thin delegate

// ResetWithSeed replaces the registry content and the reset baseline.
func (s *Stateful) ResetWithSeed(seedYAML []byte) error {
	sd, err := seed.Parse("seed", seedYAML)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return s.reg.ResetWithSeed(sd) //nolint:wrapcheck // thin delegate
}

// Now returns the virtual time.
func (s *Stateful) Now() time.Time { return s.reg.Now() }

// AdvanceBy advances the clock by an offset spec such as "24h" or "1M".
func (s *Stateful) AdvanceBy(spec string) (time.Time, error) { return s.reg.AdvanceBy(spec) } //nolint:wrapcheck // thin delegate

// SetClock sets the virtual clock.
func (s *Stateful) SetClock(t time.Time) (time.Time, error) { return s.reg.SetClock(t) } //nolint:wrapcheck // thin delegate

// Settle applies time-driven changes at the current virtual time.
func (s *Stateful) Settle() error { return s.reg.Settle() } //nolint:wrapcheck // thin delegate

// State exports the registry as seed YAML.
func (s *Stateful) State() ([]byte, error) {
	st, err := s.reg.State()
	if err != nil {
		return nil, err //nolint:wrapcheck // thin delegate
	}
	return seed.Marshal(st) //nolint:wrapcheck // thin delegate
}

// SetPolicy replaces the failing nameserver and domain lists.
func (s *Stateful) SetPolicy(failingNameservers, failingDomains []string) error {
	return s.reg.SetPolicy(rrisim.Policy{FailingNameservers: failingNameservers, FailingDomains: failingDomains}) //nolint:wrapcheck // thin delegate
}

// serveConn serves one client; it mirrors the scripted binary's connection loop.
func (s *Stateful) serveConn(conn net.Conn) {
	defer conn.Close() //nolint:errcheck // best-effort close on exit
	s.metrics.Connection()
	s.metrics.SessionOpen()
	defer s.metrics.SessionClose()

	engine := fault.NewFaultEngine(s.cfg.FaultProfile, fault.WithFraming(fault.FramingRRI))
	if action, _ := engine.OnConnect(conn); action == fault.ActionDisconnect { //nolint:errcheck // OnConnect never errors
		return
	}
	if err := conn.SetDeadline(time.Now().Add(statefulIdleTimeout)); err != nil {
		s.logf("mock-rri: SetDeadline: %v", err)
		return
	}
	if engine.AfterGreeting() == fault.ActionDisconnect {
		return
	}
	br := bufio.NewReader(conn)
	if _, err := br.Peek(1); err != nil {
		return
	}
	engine.Reseed(s.cfg.RandSeed, s.connSeq.Add(1))

	var sess rrisim.Session
	for {
		frame, err := ReadRRIFrameLimit(br, s.cfg.MaxFrame)
		if err != nil {
			if !isQuietReadError(err) {
				s.logf("mock-rri: %s: closing connection: %v", conn.RemoteAddr(), err)
			}
			return
		}
		fields := ParseKV(string(frame))
		action := strings.ToUpper(firstField(fields, "action"))
		s.logf("rri <- %q", action)

		switch action {
		case "LOGIN":
			if u := fields["user"]; len(u) > 0 {
				engine.SetLogin(u[0])
			}
			la, _ := engine.OnLoginAttempt(conn) //nolint:errcheck // never errors
			switch la {
			case fault.ActionHang:
				continue
			case fault.ActionDisconnect:
				return
			case fault.ActionAllow, fault.ActionMismatch:
				// proceed with the normal login below
			case fault.ActionDeny:
				body := []byte(fmt.Sprintf("RESULT: failed\nSTID: %s\n", s.reg.NextSTID()))
				if err := writeStatefulFrame(conn, engine, body); err != nil {
					s.logf("mock-rri: write LOGIN-deny: %v", err)
					return
				}
				continue
			}
			if d := engine.LoginDelay(); d > 0 {
				time.Sleep(d)
			}
			resp := s.reg.Login(&sess, fields)
			s.metrics.Login(resp.Succeeded())
			if err := writeStatefulFrame(conn, engine, resp.Render(s.reg.NextSTID())); err != nil {
				s.logf("mock-rri: write LOGIN response: %v", err)
				return
			}

		case "LOGOUT":
			resp := s.reg.Handle(&sess, fields, rrisim.HandleOptions{})
			if err := writeStatefulFrame(conn, engine, resp.Render(s.reg.NextSTID())); err != nil {
				s.logf("mock-rri: write LOGOUT response: %v", err)
			}
			return

		default:
			opAction, delay := engine.OnCommand(rrisim.ClassifyCommand(fields), string(frame))
			if delay > 0 {
				time.Sleep(delay)
			}
			if opAction == fault.ActionDisconnect {
				return
			}
			start := time.Now()
			resp := s.reg.Handle(&sess, fields, rrisim.HandleOptions{Mismatch: opAction == fault.ActionMismatch})
			s.metrics.Command(action, resp.Succeeded(), time.Since(start))
			body := resp.Render(s.reg.NextSTID())
			out, act := engine.ApplyResponseFault(conn, body)
			if act == fault.ActionDisconnect {
				return
			}
			if err := writeStatefulFrame(conn, engine, out); err != nil {
				s.logf("mock-rri: write response: %v", err)
				return
			}
		}
	}
}

// writeStatefulFrame writes one RRI frame, split into pieces when split_writes is configured.
func writeStatefulFrame(conn net.Conn, engine *fault.FaultEngine, body []byte) error {
	spec, ok := engine.SplitSpec()
	if !ok {
		return WriteRRIFrame(conn, body)
	}
	buf := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(body))) //nolint:gosec // small generated response
	copy(buf[4:], body)
	return fault.SplitWrite(conn, buf, spec) //nolint:wrapcheck // callers log
}

// isQuietReadError reports whether a frame read error is an ordinary disconnect or timeout.
func isQuietReadError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
