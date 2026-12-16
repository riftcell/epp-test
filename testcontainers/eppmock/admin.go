package eppmock

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrAdminNotEnabled is returned by AdminAddr and every admin helper when the container was started without WithAdmin.
var ErrAdminNotEnabled = errors.New("eppmock: admin listener not enabled; start the container with WithAdmin")

// ErrAdminDisabled is an alias of ErrAdminNotEnabled; errors.Is matches either name.
var ErrAdminDisabled = ErrAdminNotEnabled

// newToken returns a random 128-bit hex token (crypto/rand).
func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("eppmock: generate admin token: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// AdminAddr returns the host:port of the admin HTTP listener (API: /healthz,
// /reset, /clock/advance, /clock/set, /state, /info, /poll/enqueue, /status).
// The helpers Reset, Advance, AdvanceBy, SetClock, Enqueue and RegistryState use the
// admin token internally, so WithAdminToken is only needed for direct HTTP
// access to the listener.
func (c *EPPContainer) AdminAddr(ctx context.Context) (string, error) {
	if c == nil || !c.admin {
		return "", ErrAdminDisabled
	}
	if c.stopped.Load() {
		return "", errors.New("eppmock: container was stopped by Recording")
	}
	if c.adminAddrOverride != "" {
		return c.adminAddrOverride, nil
	}
	if c.DockerContainer == nil {
		return "", ErrAdminDisabled
	}
	addr, err := c.PortEndpoint(ctx, AdminPort, "")
	if err != nil {
		return "", fmt.Errorf("eppmock: admin endpoint: %w", err)
	}
	return addr, nil
}

// adminDo performs one authenticated admin request. in (when non-nil) is sent as a JSON body.
// out may be nil (body ignored), *json.RawMessage (raw body) or any JSON-decodable pointer.
func (c *EPPContainer) adminDo(ctx context.Context, method, path string, q url.Values, in, out any) (err error) {
	addr, err := c.AdminAddr(ctx)
	if err != nil {
		return err
	}
	target := "http://" + addr + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	var body io.Reader = http.NoBody
	if in != nil {
		raw, merr := json.Marshal(in)
		if merr != nil {
			return fmt.Errorf("eppmock: %s %s: encode body: %w", method, path, merr)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("eppmock: %s %s: %w", method, path, err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.adminToken)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("eppmock: %s %s: %w", method, path, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("eppmock: %s %s: close body: %w", method, path, cerr))
		}
	}()
	if resp.StatusCode != http.StatusOK {
		b, rerr := io.ReadAll(io.LimitReader(resp.Body, 512))
		if rerr != nil {
			b = []byte("<unreadable body>")
		}
		return fmt.Errorf("eppmock: %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	switch o := out.(type) {
	case nil:
		return nil
	case *json.RawMessage:
		b, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if rerr != nil {
			return fmt.Errorf("eppmock: %s %s: read body: %w", method, path, rerr)
		}
		*o = b
		return nil
	default:
		if derr := json.NewDecoder(resp.Body).Decode(out); derr != nil {
			return fmt.Errorf("eppmock: %s %s: decode response: %w", method, path, derr)
		}
		return nil
	}
}

// Reset restores the registry to the startup seed via POST /reset.
func (c *EPPContainer) Reset(ctx context.Context) error {
	return c.adminDo(ctx, http.MethodPost, "/reset", nil, nil, nil)
}

func (c *EPPContainer) clockCall(ctx context.Context, path string, q url.Values, in any) (time.Time, error) {
	var resp struct {
		Now string `json:"now"`
	}
	if err := c.adminDo(ctx, http.MethodPost, path, q, in, &resp); err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339, resp.Now)
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %s: parse now %q: %w", path, resp.Now, err)
	}
	return t, nil
}

// Advance moves the simulated registry clock forward by d (must be positive) and returns the new time.
func (c *EPPContainer) Advance(ctx context.Context, d time.Duration) (time.Time, error) {
	if _, err := c.AdminAddr(ctx); err != nil {
		return time.Time{}, err
	}
	if d <= 0 {
		return time.Time{}, fmt.Errorf("eppmock: advance: duration must be positive, got %s", d)
	}
	return c.clockCall(ctx, "/clock/advance", nil, map[string]string{"duration": d.String()})
}

// AdvanceBy advances the simulated clock by a calendar spec such as +1y or +2m
// (a year is not a fixed time.Duration) and returns the new time.
func (c *EPPContainer) AdvanceBy(ctx context.Context, spec string) (time.Time, error) {
	if _, err := c.AdminAddr(ctx); err != nil {
		return time.Time{}, err
	}
	if spec == "" {
		return time.Time{}, errors.New("eppmock: advance by: spec is required")
	}
	return c.clockCall(ctx, "/clock/advance", url.Values{"by": {spec}}, nil)
}

// SetClock sets the simulated clock to t (UTC, second precision) and returns the new time.
func (c *EPPContainer) SetClock(ctx context.Context, t time.Time) (time.Time, error) {
	return c.clockCall(ctx, "/clock/set", nil, map[string]string{"time": t.UTC().Format(time.RFC3339)})
}

// Enqueue queues a poll message for registrar and returns the message id.
func (c *EPPContainer) Enqueue(ctx context.Context, registrar, msg string) (string, error) {
	if _, err := c.AdminAddr(ctx); err != nil {
		return "", err
	}
	if registrar == "" || msg == "" {
		return "", errors.New("eppmock: enqueue: registrar and msg are required")
	}
	var resp struct {
		ID any `json:"id"`
	}
	in := map[string]string{"registrar": registrar, "msg": msg}
	if err := c.adminDo(ctx, http.MethodPost, "/poll/enqueue", nil, in, &resp); err != nil {
		return "", err
	}
	return fmt.Sprint(resp.ID), nil
}

// RegistryState returns the registry state as raw JSON, optionally scoped to registrar. Decode it into a
// caller-defined type:
//
//	raw, _ := c.RegistryState(ctx, "reg")
//	var st struct{ Domains []json.RawMessage `json:"domains"` }
//	_ = json.Unmarshal(raw, &st)
func (c *EPPContainer) RegistryState(ctx context.Context, registrar string) (json.RawMessage, error) {
	var q url.Values
	if registrar != "" {
		q = url.Values{"registrar": {registrar}}
	}
	var raw json.RawMessage
	if err := c.adminDo(ctx, http.MethodGet, "/state", q, nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
