package proxy

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/epp/record"
)

// Config configures a Proxy.
type Config struct {
	Upstream    string         // host:port, fixed for the proxy's lifetime
	UpstreamTLS *tls.Config    // from BuildUpstreamTLS
	Recorder    *record.Writer // required
	MaxFrame    int            // <= 0: frame.DefaultMaxFrame
	IdleTimeout time.Duration  // per-frame read deadline on both sides; <= 0: 5m
	DialTimeout time.Duration  // <= 0: 15s
}

// Stats are the proxy's counters.
type Stats struct{ Sessions, LoginPassthrough, Relayed, Unrecorded int64 }

// Proxy is a recording EPP proxy for one fixed upstream.
type Proxy struct {
	cfg Config

	wg      sync.WaitGroup
	mu      sync.Mutex
	conns   map[net.Conn]struct{}
	closing bool

	sessions, login, relayed, unrecorded atomic.Int64
}

// New validates cfg and returns a Proxy.
func New(cfg Config) (*Proxy, error) {
	if cfg.Recorder == nil {
		return nil, errors.New("proxy: Recorder is required")
	}
	if _, _, err := ParseUpstream(cfg.Upstream); err != nil {
		return nil, err
	}
	if cfg.UpstreamTLS == nil {
		return nil, errors.New("proxy: UpstreamTLS is required")
	}
	if cfg.MaxFrame <= 0 {
		cfg.MaxFrame = frame.DefaultMaxFrame
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 5 * time.Minute
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 15 * time.Second
	}
	return &Proxy{cfg: cfg, conns: make(map[net.Conn]struct{})}, nil
}

// Stats returns a snapshot of the counters.
func (p *Proxy) Stats() Stats {
	return Stats{Sessions: p.sessions.Load(), LoginPassthrough: p.login.Load(), Relayed: p.relayed.Load(), Unrecorded: p.unrecorded.Load()}
}

func (p *Proxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closing {
		return false
	}
	p.conns[c] = struct{}{}
	return true
}

func (p *Proxy) untrack(c net.Conn) {
	p.mu.Lock()
	delete(p.conns, c)
	p.mu.Unlock()
}

func (p *Proxy) closeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closing = true
	for c := range p.conns {
		_ = c.Close() //nolint:errcheck // best-effort close
	}
}

// Serve accepts client connections on ln (already TLS-wrapped) until ctx is cancelled. It returns nil after
// cancellation, otherwise the terminal accept error.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener) error {
	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			log.Printf("proxy: shutting down")
		case <-stop:
		}
		_ = ln.Close() //nolint:errcheck // unblocks Accept
		p.closeAll()
	}()
	defer func() {
		close(stop)
		<-watcherDone
		p.wg.Wait()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return fmt.Errorf("proxy: accept: %w", err)
		}
		if !p.track(conn) {
			_ = conn.Close() //nolint:errcheck // shutting down
			continue
		}
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			defer p.untrack(conn)
			defer conn.Close() //nolint:errcheck // best-effort close
			p.handle(ctx, conn)
		}()
	}
}

func (p *Proxy) readFrame(c net.Conn) ([]byte, error) {
	_ = c.SetReadDeadline(time.Now().Add(p.cfg.IdleTimeout)) //nolint:errcheck // a dead conn fails the read
	b, err := frame.ReadFrameLimit(c, p.cfg.MaxFrame)
	if err != nil {
		return nil, fmt.Errorf("read frame: %w", err)
	}
	return b, nil
}

func (p *Proxy) handle(ctx context.Context, client net.Conn) {
	p.sessions.Add(1)
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: p.cfg.DialTimeout}, Config: p.cfg.UpstreamTLS.Clone()}
	// Always the fixed upstream; nothing from the client selects the target.
	up, err := d.DialContext(ctx, "tcp", p.cfg.Upstream)
	if err != nil {
		log.Printf("proxy: upstream dial failed: %v", err)
		return
	}
	defer up.Close() //nolint:errcheck // best-effort close
	if !p.track(up) {
		return
	}
	defer p.untrack(up)

	g, err := p.readFrame(up)
	if err != nil {
		return
	}
	p.cfg.Recorder.ObserveGreeting(g)
	if frame.WriteFrame(client, g) != nil {
		return
	}

	for {
		req, err := p.readFrame(client)
		if err != nil {
			return
		}
		res := command.Parse(req)
		if frame.WriteFrame(up, req) != nil {
			return
		}
		resp, err := p.readFrame(up)
		if err != nil {
			return
		}
		if frame.WriteFrame(client, resp) != nil {
			return
		}
		switch {
		case res.Name == "login":
			// Assumption A-05 (RESEARCH open question 2): login (success or failure) is relayed, never recorded, only this fixed line is logged.
			p.login.Add(1)
			log.Print("proxy: login passthrough")
			req, resp = nil, nil //nolint:ineffassign,wastedassign // drop references to credentials
		case res.Name == "logout":
			return
		case res.Name == "hello":
		case res.Guard != command.GuardNone || res.Malformed || res.Name == "":
			p.unrecorded.Add(1)
		default:
			_ = p.cfg.Recorder.Record(req, resp) //nolint:errcheck // a recorder failure must not break the relay
			p.relayed.Add(1)
		}
	}
}
