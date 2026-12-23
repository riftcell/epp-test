package eppmock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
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

// client builds the shared admin client for this container.
func (c *EPPContainer) client(ctx context.Context) (*adminclient.Client, error) {
	addr, err := c.AdminAddr(ctx)
	if err != nil {
		return nil, err
	}
	return adminclient.New(addr, c.adminToken), nil
}

// Reset restores the registry to the startup seed via POST /reset.
func (c *EPPContainer) Reset(ctx context.Context) error {
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if err := cl.Reset(ctx); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// ResetRegistrar restores one registrar's seeded state via POST /reset?registrar=.
// Needs image >= 1.5.0; an older image answers 404.
func (c *EPPContainer) ResetRegistrar(ctx context.Context, registrar string) error {
	if err := c.gate("ResetRegistrar"); err != nil {
		return err
	}
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if err := cl.ResetRegistrar(ctx, registrar); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// Settle runs pending registry lifecycle work via POST /settle and returns the new
// simulated time. Needs image >= 1.5.0; an older image answers 404.
func (c *EPPContainer) Settle(ctx context.Context) (time.Time, error) {
	if err := c.gate("Settle"); err != nil {
		return time.Time{}, err
	}
	cl, err := c.client(ctx)
	if err != nil {
		return time.Time{}, err
	}
	raw, err := cl.Settle(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %w", err)
	}
	return parseNow("settle", raw)
}

// RegistrarSessions holds per-registrar session counters.
type RegistrarSessions struct {
	Logins      uint64 `json:"logins"`
	Logouts     uint64 `json:"logouts"`
	Disconnects uint64 `json:"disconnects"`
	Active      int    `json:"active"`
}

// Sessions is the GET /sessions response.
type Sessions struct {
	Registrars map[string]RegistrarSessions `json:"registrars"`
	Active     int                          `json:"active"`
}

// Sessions returns session counters via GET /sessions.
// Needs image >= 1.5.0; an older image answers 404.
func (c *EPPContainer) Sessions(ctx context.Context) (Sessions, error) {
	if err := c.gate("Sessions"); err != nil {
		return Sessions{}, err
	}
	var out Sessions
	cl, err := c.client(ctx)
	if err != nil {
		return out, err
	}
	raw, err := cl.Sessions(ctx)
	if err != nil {
		return out, fmt.Errorf("eppmock: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Sessions{}, fmt.Errorf("eppmock: %w", err)
	}
	return out, nil
}

// SetPassword changes the login password of clID at runtime via PUT /auth/{clID}.
// Needs image >= 1.5.0; an older image answers 404.
func (c *EPPContainer) SetPassword(ctx context.Context, clID, password string) error {
	if err := c.gate("SetPassword"); err != nil {
		return err
	}
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if err := cl.SetPassword(ctx, clID, password); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

func parseNow(path string, raw json.RawMessage) (time.Time, error) {
	var resp struct {
		Now string `json:"now"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %s: decode response: %w", path, err)
	}
	t, err := time.Parse(time.RFC3339, resp.Now)
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %s: parse now %q: %w", path, resp.Now, err)
	}
	return t, nil
}

// Advance moves the simulated registry clock forward by d (must be positive) and returns the new time.
func (c *EPPContainer) Advance(ctx context.Context, d time.Duration) (time.Time, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if d <= 0 {
		return time.Time{}, fmt.Errorf("eppmock: advance: duration must be positive, got %s", d)
	}
	raw, err := cl.Advance(ctx, d.String())
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %w", err)
	}
	return parseNow("/clock/advance", raw)
}

// AdvanceBy advances the simulated clock by a calendar spec such as +1y or +2m
// (a year is not a fixed time.Duration) and returns the new time.
func (c *EPPContainer) AdvanceBy(ctx context.Context, spec string) (time.Time, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if spec == "" {
		return time.Time{}, errors.New("eppmock: advance by: spec is required")
	}
	raw, err := cl.AdvanceBy(ctx, spec)
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %w", err)
	}
	return parseNow("/clock/advance", raw)
}

// SetClock sets the simulated clock to t (UTC, second precision) and returns the new time.
func (c *EPPContainer) SetClock(ctx context.Context, t time.Time) (time.Time, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return time.Time{}, err
	}
	raw, err := cl.SetClock(ctx, t.UTC().Format(time.RFC3339))
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %w", err)
	}
	return parseNow("/clock/set", raw)
}

// EnqueueMessage queues a poll message with an optional payload (resData, ext, panData, transfer, qDate) for
// spec.Registrar and returns the message id. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) EnqueueMessage(ctx context.Context, spec adminclient.MessageSpec) (string, error) {
	if c == nil || !c.admin {
		return "", ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"EnqueueMessage"}); err != nil {
			return "", err
		}
	}
	cl, err := c.client(ctx)
	if err != nil {
		return "", err
	}
	if spec.Registrar == "" || spec.Msg == "" {
		return "", errors.New("eppmock: enqueue: registrar and msg are required")
	}
	raw, err := cl.EnqueueMessage(ctx, spec)
	if err != nil {
		return "", fmt.Errorf("eppmock: %w", err)
	}
	var resp struct {
		ID any `json:"id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("eppmock: POST /poll/enqueue: decode response: %w", err)
	}
	return fmt.Sprint(resp.ID), nil
}

// LockDomain applies a registry lock to domain for registrar. It needs WithAdmin and an image >= 1.5.0; a domain
// that is already locked returns the server's refusal.
func (c *EPPContainer) LockDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "LockDomain", registrar, domain, (*adminclient.Client).LockDomain)
}

// UnlockDomain removes a registry lock. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) UnlockDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "UnlockDomain", registrar, domain, (*adminclient.Client).UnlockDomain)
}

// SuspendDomain adds serverHold to domain. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) SuspendDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "SuspendDomain", registrar, domain, (*adminclient.Client).SuspendDomain)
}

// ReinstateDomain lifts a suspension. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) ReinstateDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "ReinstateDomain", registrar, domain, (*adminclient.Client).ReinstateDomain)
}

// OpenVerificationCase opens a verification case on domain. Each deadline is an RFC 3339 time or an offset such
// as "10d"; both empty selects the image profile defaults. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) OpenVerificationCase(ctx context.Context, registrar, domain, deactivation, deletion string) (adminclient.VerificationCase, error) {
	if c == nil || !c.admin {
		return adminclient.VerificationCase{}, ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"OpenVerificationCase"}); err != nil {
			return adminclient.VerificationCase{}, err
		}
	}
	cl, err := c.client(ctx)
	if err != nil {
		return adminclient.VerificationCase{}, err
	}
	if domain == "" {
		return adminclient.VerificationCase{}, errors.New("eppmock: openverificationcase: domain is required")
	}
	vc, err := cl.OpenVerificationCase(ctx, registrar, domain, deactivation, deletion)
	if err != nil {
		return adminclient.VerificationCase{}, fmt.Errorf("eppmock: %w", err)
	}
	return vc, nil
}

// ReportVerificationCase closes the open case of domain as a success report. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) ReportVerificationCase(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "ReportVerificationCase", registrar, domain, (*adminclient.Client).ReportVerificationCase)
}

func (c *EPPContainer) domainAction(ctx context.Context, gate, registrar, domain string, fn func(*adminclient.Client, context.Context, string, string) error) error {
	if c == nil || !c.admin {
		return ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{gate}); err != nil {
			return err
		}
	}
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if domain == "" {
		return fmt.Errorf("eppmock: %s: domain is required", strings.ToLower(gate))
	}
	if err := fn(cl, ctx, registrar, domain); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// ApprovePending approves the pending action of domain; registrar is the requesting registrar. Nothing pending
// returns the server's refusal. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) ApprovePending(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "ApprovePending", registrar, domain, (*adminclient.Client).ApprovePending)
}

// DenyPending drops the pending action of domain. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) DenyPending(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "DenyPending", registrar, domain, (*adminclient.Client).DenyPending)
}

// CleanupContacts deletes every contact no domain references and returns the deleted ids per sponsoring registrar.
// A non-empty registrar limits the pass to that registrar. It needs WithAdmin and an image >= 1.5.0.
func (c *EPPContainer) CleanupContacts(ctx context.Context, registrar string) (map[string][]string, error) {
	if c == nil || !c.admin {
		return nil, ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"CleanupContacts"}); err != nil {
			return nil, err
		}
	}
	cl, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	out, err := cl.CleanupContacts(ctx, registrar)
	if err != nil {
		return nil, fmt.Errorf("eppmock: %w", err)
	}
	return out, nil
}

// Enqueue queues a poll message for registrar and returns the message id.
func (c *EPPContainer) Enqueue(ctx context.Context, registrar, msg string) (string, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return "", err
	}
	if registrar == "" || msg == "" {
		return "", errors.New("eppmock: enqueue: registrar and msg are required")
	}
	in, err := json.Marshal(map[string]string{"registrar": registrar, "msg": msg})
	if err != nil {
		return "", fmt.Errorf("eppmock: POST /poll/enqueue: encode body: %w", err)
	}
	raw, err := cl.Enqueue(ctx, in)
	if err != nil {
		return "", fmt.Errorf("eppmock: %w", err)
	}
	var resp struct {
		ID any `json:"id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("eppmock: POST /poll/enqueue: decode response: %w", err)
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
	cl, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := cl.State(ctx, registrar)
	if err != nil {
		return nil, fmt.Errorf("eppmock: %w", err)
	}
	return raw, nil
}

// LookupDomain returns the domain with the given name from the registry state of registrar as raw JSON. Names match
// case-insensitively and a trailing dot is ignored, like State().Domain in pkg/mock/epp; pass IDN names in ACE form.
// The bool reports whether the domain was found. Needs image 1.5.0 or newer.
func (c *EPPContainer) LookupDomain(ctx context.Context, registrar, name string) (json.RawMessage, bool, error) {
	return c.lookup(ctx, registrar, "domains", "name", name, normalizeLookupName)
}

// LookupContact returns the contact with the given id from the registry state of registrar as raw JSON. Ids match exactly.
// The bool reports whether the contact was found. Needs image 1.5.0 or newer.
func (c *EPPContainer) LookupContact(ctx context.Context, registrar, id string) (json.RawMessage, bool, error) {
	return c.lookup(ctx, registrar, "contacts", "id", id, func(s string) string { return s })
}

// LookupHost returns the host with the given name from the registry state of registrar as raw JSON. Names match
// case-insensitively and a trailing dot is ignored; pass IDN names in ACE form. The bool reports whether the host
// was found. Needs image 1.5.0 or newer.
func (c *EPPContainer) LookupHost(ctx context.Context, registrar, name string) (json.RawMessage, bool, error) {
	return c.lookup(ctx, registrar, "hosts", "name", name, normalizeLookupName)
}

// normalizeLookupName lower-cases s and drops one trailing dot.
func normalizeLookupName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

// lookup reads GET /state and returns the element of the listKey array whose field matches want under norm.
func (c *EPPContainer) lookup(ctx context.Context, registrar, listKey, field, want string, norm func(string) string) (json.RawMessage, bool, error) {
	if c == nil || !c.admin {
		return nil, false, ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"StateLookup"}); err != nil {
			return nil, false, err
		}
	}
	if strings.TrimSpace(want) == "" {
		return nil, false, errors.New("eppmock: lookup: name is required")
	}
	raw, err := c.RegistryState(ctx, registrar)
	if err != nil {
		return nil, false, err
	}
	var st map[string]json.RawMessage
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, false, fmt.Errorf("eppmock: GET /state: decode response: %w", err)
	}
	var list []json.RawMessage
	if b, ok := st[listKey]; ok && len(b) > 0 {
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, false, fmt.Errorf("eppmock: GET /state: decode %s: %w", listKey, err)
		}
	}
	target := norm(want)
	for _, el := range list {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(el, &obj); err != nil {
			continue
		}
		var v string
		if err := json.Unmarshal(obj[field], &v); err != nil {
			continue
		}
		if norm(v) == target {
			return el, true, nil
		}
	}
	return nil, false, nil
}

// AdminURL returns the host:port of the RRI admin HTTP listener. It needs a container started with WithRRIStateful and WithAdmin (image >= 1.5.0).
func (c *RRIContainer) AdminURL(ctx context.Context) (string, error) {
	if c == nil || !c.admin {
		return "", ErrAdminDisabled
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

func (c *RRIContainer) client(ctx context.Context) (*adminclient.Client, error) {
	addr, err := c.AdminURL(ctx)
	if err != nil {
		return nil, err
	}
	return adminclient.New(addr, c.adminToken), nil
}

// Reset restores the stateful RRI registry to its startup seed via POST /reset. Needs image >= 1.5.0.
func (c *RRIContainer) Reset(ctx context.Context) error {
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if err := cl.Reset(ctx); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// ResetWithSeed replaces the registry with the given seed YAML via POST /reset. Needs image >= 1.5.0.
func (c *RRIContainer) ResetWithSeed(ctx context.Context, seedYAML []byte) error {
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if err := cl.ResetWithSeed(ctx, seedYAML); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// AdvanceBy advances the simulated clock by spec (for example "24h" or "30d") and returns the new time. Needs image >= 1.5.0.
func (c *RRIContainer) AdvanceBy(ctx context.Context, spec string) (time.Time, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if spec == "" {
		return time.Time{}, errors.New("eppmock: advance by: spec is required")
	}
	raw, err := cl.AdvanceBy(ctx, spec)
	if err != nil {
		return time.Time{}, fmt.Errorf("eppmock: %w", err)
	}
	return parseNow("/clock/advance", raw)
}

// RegistryState returns the registry state JSON via GET /state. Needs image >= 1.5.0.
func (c *RRIContainer) RegistryState(ctx context.Context) ([]byte, error) {
	cl, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := cl.State(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("eppmock: %w", err)
	}
	return raw, nil
}

// SetPolicy sets the failing nameserver and domain lists via PUT /policy. Needs image >= 1.5.0.
func (c *RRIContainer) SetPolicy(ctx context.Context, failingNameservers, failingDomains []string) error {
	cl, err := c.client(ctx)
	if err != nil {
		return err
	}
	if err := cl.SetPolicy(ctx, failingNameservers, failingDomains); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// gateRRI returns ErrImageTooOld when the recorded image label is below the minimum for gate.
func (c *RRIContainer) gateRRI(gate string) error {
	if c.labelKnown {
		return checkImageVersion(c.image, c.imageLabel, []string{gate})
	}
	return nil
}

// AuthInfo2 reads the AuthInfo2 code of a domain via GET /domains/{name}/authinfo2. Needs WithRRIStateful, WithAdmin and image >= 1.5.0.
func (c *RRIContainer) AuthInfo2(ctx context.Context, domain string) (adminclient.AuthInfo2, error) {
	if c == nil || !c.admin {
		return adminclient.AuthInfo2{}, ErrAdminNotEnabled
	}
	if err := c.gateRRI("RRIAuthInfo2"); err != nil {
		return adminclient.AuthInfo2{}, err
	}
	cl, err := c.client(ctx)
	if err != nil {
		return adminclient.AuthInfo2{}, err
	}
	ai, err := cl.RRIAuthInfo2(ctx, domain)
	if err != nil {
		return adminclient.AuthInfo2{}, fmt.Errorf("eppmock: %w", err)
	}
	return ai, nil
}

// Metrics returns the raw Prometheus text from GET /metrics of the RRI admin listener. Needs WithRRIStateful, WithAdmin and image >= 1.5.0.
func (c *RRIContainer) Metrics(ctx context.Context) ([]byte, error) {
	if c == nil || !c.admin {
		return nil, ErrAdminNotEnabled
	}
	if err := c.gateRRI("RRIMetrics"); err != nil {
		return nil, err
	}
	cl, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	b, err := cl.Metrics(ctx)
	if err != nil {
		return nil, fmt.Errorf("eppmock: %w", err)
	}
	return b, nil
}

// Latency returns the RRI command latency histograms parsed from GET /metrics (rri_mock_command_duration_seconds).
// Series use the RRI action as Command and the result as ResultClass. Needs WithRRIStateful, WithAdmin and image >= 1.5.0.
func (c *RRIContainer) Latency(ctx context.Context) (adminclient.LatencySnapshot, error) {
	b, err := c.Metrics(ctx)
	if err != nil {
		return adminclient.LatencySnapshot{}, err
	}
	snap, err := adminclient.ParseLatencyFamily(b, adminclient.RRILatencyMetricName)
	if err != nil {
		return adminclient.LatencySnapshot{}, fmt.Errorf("eppmock: parse latency: %w", err)
	}
	return snap, nil
}
