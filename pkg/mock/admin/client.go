package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to the admin listener of a mock server.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New returns a client for baseURL ("host:port" or a full URL) using the bearer token (may be empty).
func New(baseURL, token string) *Client {
	if !strings.Contains(baseURL, "://") {
		baseURL = "http://" + baseURL
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// StatusError is returned for a non-2xx admin response.
type StatusError struct {
	Status int
	msg    string
}

func (e *StatusError) Error() string { return e.msg }

func (c *Client) do(ctx context.Context, method, path string, q url.Values, contentType string, body []byte) (out []byte, err error) {
	target := c.BaseURL + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	var rd io.Reader = http.NoBody
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, fmt.Errorf("admin %s %s: %w", method, path, err)
	}
	if body != nil && contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("admin %s %s: %w", method, path, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("admin %s %s: close body: %w", method, path, cerr))
		}
	}()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, rerr := io.ReadAll(io.LimitReader(resp.Body, 512))
		if rerr != nil {
			b = []byte("<unreadable body>")
		}
		return nil, &StatusError{Status: resp.StatusCode, msg: fmt.Sprintf("admin %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(b)))}
	}
	b, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if rerr != nil {
		return nil, fmt.Errorf("admin %s %s: read body: %w", method, path, rerr)
	}
	return b, nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, q url.Values, ct string, body []byte) (json.RawMessage, error) {
	b, err := c.do(ctx, method, path, q, ct, body)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// Healthz checks GET /healthz.
func (c *Client) Healthz(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodGet, "/healthz", nil, "", nil)
	return err
}

// Reset restores the startup seed via POST /reset.
func (c *Client) Reset(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodPost, "/reset", nil, "", nil)
	return err
}

// ResetWithSeed resets to the given seed YAML (POST /reset with a body).
func (c *Client) ResetWithSeed(ctx context.Context, seedYAML []byte) error {
	_, err := c.do(ctx, http.MethodPost, "/reset", nil, "application/yaml", seedYAML)
	return err
}

// ResetRegistrar restores one registrar's seeded state (POST /reset?registrar=).
// Statuses: 204 success, 404 unknown registrar, 409 when the server mode forbids it.
func (c *Client) ResetRegistrar(ctx context.Context, registrar string) error {
	_, err := c.do(ctx, http.MethodPost, "/reset", url.Values{"registrar": {registrar}}, "", nil)
	return err
}

// Settle runs the pending registry lifecycle work and returns the JSON body (POST /settle).
// Statuses: 200 success, 409 when the server mode forbids it.
func (c *Client) Settle(ctx context.Context) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodPost, "/settle", nil, "", nil)
}

// Sessions returns per-registrar session counters as JSON (GET /sessions).
// Statuses: 200 success.
func (c *Client) Sessions(ctx context.Context) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodGet, "/sessions", nil, "", nil)
}

// SetPassword changes the login password of clID at runtime (PUT /auth/{clID}).
// Statuses: 204 success, 400 bad body, 404 unknown registrar. The password is
// never included in returned errors.
func (c *Client) SetPassword(ctx context.Context, clID, password string) error {
	body, err := json.Marshal(map[string]string{"password": password})
	if err != nil {
		return errors.New("admin: encode password")
	}
	_, err = c.do(ctx, http.MethodPut, "/auth/"+url.PathEscape(clID), nil, "application/json", body)
	return err
}

// SetPolicy replaces the stateful RRI mock's failing nameserver and failing domain lists (PUT /policy).
// Statuses: 200 success, 400 bad body. An empty list clears that list.
func (c *Client) SetPolicy(ctx context.Context, failingNameservers, failingDomains []string) error {
	body, err := json.Marshal(struct {
		FailingNameservers []string `json:"failing_nameservers,omitempty"`
		FailingDomains     []string `json:"failing_domains,omitempty"`
	}{failingNameservers, failingDomains})
	if err != nil {
		return fmt.Errorf("admin: encode policy: %w", err)
	}
	_, err = c.do(ctx, http.MethodPut, "/policy", nil, "application/json", body)
	return err
}

// AdvanceBy advances the clock by a spec such as "+1y" or "36h" (POST /clock/advance?by=).
func (c *Client) AdvanceBy(ctx context.Context, spec string) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodPost, "/clock/advance", url.Values{"by": {spec}}, "", nil)
}

// Advance advances the clock by a Go duration string such as "36h0m0s" (POST /clock/advance with a JSON body).
func (c *Client) Advance(ctx context.Context, duration string) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]string{"duration": duration})
	if err != nil {
		return nil, fmt.Errorf("admin: encode duration: %w", err)
	}
	return c.doRaw(ctx, http.MethodPost, "/clock/advance", nil, "application/json", body)
}

// SetClock sets the clock to an RFC 3339 time (POST /clock/set).
func (c *Client) SetClock(ctx context.Context, rfc3339 string) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]string{"time": rfc3339})
	if err != nil {
		return nil, fmt.Errorf("admin: encode clock: %w", err)
	}
	return c.doRaw(ctx, http.MethodPost, "/clock/set", nil, "application/json", body)
}

// State returns the registry state, optionally scoped to registrar (GET /state).
func (c *Client) State(ctx context.Context, registrar string) (json.RawMessage, error) {
	var q url.Values
	if registrar != "" {
		q = url.Values{"registrar": {registrar}}
	}
	return c.doRaw(ctx, http.MethodGet, "/state", q, "", nil)
}

// Metrics returns the Prometheus text exposition (GET /metrics).
func (c *Client) Metrics(ctx context.Context) ([]byte, error) {
	return c.do(ctx, http.MethodGet, "/metrics", nil, "", nil)
}

// Info returns the profile info (GET /info).
func (c *Client) Info(ctx context.Context) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodGet, "/info", nil, "", nil)
}

// Enqueue queues a poll message; body is the JSON accepted by POST /poll/enqueue.
func (c *Client) Enqueue(ctx context.Context, body []byte) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodPost, "/poll/enqueue", nil, "application/json", body)
}

// PanData is the pending-action poll payload of a MessageSpec.
type PanData struct {
	Name   string `json:"name"`
	Result bool   `json:"result"`
	Date   string `json:"date,omitempty"`
	ClTRID string `json:"clTRID,omitempty"`
	SvTRID string `json:"svTRID,omitempty"`
}

// TransferData is the transfer poll payload of a MessageSpec; Object is "" (domain) or "contact".
type TransferData struct {
	Object   string `json:"object,omitempty"`
	Name     string `json:"name,omitempty"`
	TrStatus string `json:"trStatus,omitempty"`
	ReID     string `json:"reID,omitempty"`
	ReDate   string `json:"reDate,omitempty"`
	AcID     string `json:"acID,omitempty"`
	AcDate   string `json:"acDate,omitempty"`
	ExDate   string `json:"exDate,omitempty"`
}

// MessageSpec is the POST /poll/enqueue body. Ext and ResData are raw XML fragments whose prefixes must be
// bound inside the fragment; QDate is an absolute RFC 3339 time or a relative offset such as "-1h".
type MessageSpec struct {
	Registrar string        `json:"registrar"`
	Msg       string        `json:"msg"`
	ResData   string        `json:"resData,omitempty"`
	Ext       string        `json:"ext,omitempty"`
	PanData   *PanData      `json:"panData,omitempty"`
	Transfer  *TransferData `json:"transfer,omitempty"`
	QDate     string        `json:"qDate,omitempty"`
}

// EnqueueMessage queues a poll message with an optional payload through POST /poll/enqueue (the route Enqueue
// uses) and returns the raw JSON response.
func (c *Client) EnqueueMessage(ctx context.Context, spec MessageSpec) (json.RawMessage, error) {
	b, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("admin: encode message: %w", err)
	}
	return c.Enqueue(ctx, b)
}

// SetStatus sets a server status; body is the POST /status JSON, op "set" is applied.
func (c *Client) SetStatus(ctx context.Context, body []byte) error {
	return c.status(ctx, "set", body)
}

// ClearStatus clears a server status; body is the POST /status JSON, op "clear" is applied.
func (c *Client) ClearStatus(ctx context.Context, body []byte) error {
	return c.status(ctx, "clear", body)
}

// status forces the op field of the JSON object in body.
func (c *Client) status(ctx context.Context, op string, body []byte) error {
	m := map[string]any{}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &m); err != nil {
			return fmt.Errorf("admin: status body: %w", err)
		}
	}
	m["op"] = op
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("admin: encode status: %w", err)
	}
	_, err = c.do(ctx, http.MethodPost, "/status", nil, "application/json", b)
	return err
}

// LockDomain applies a registry lock to domain (POST /domain/lock); registrar selects the registry under
// registrar scope. A domain that is already locked yields an error carrying the server's 409 reason.
func (c *Client) LockDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "lock", registrar, domain)
}

// UnlockDomain removes a registry lock (POST /domain/unlock).
func (c *Client) UnlockDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "unlock", registrar, domain)
}

// SuspendDomain suspends domain with serverHold (POST /domain/suspend).
func (c *Client) SuspendDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "suspend", registrar, domain)
}

// ReinstateDomain lifts a suspension (POST /domain/reinstate).
func (c *Client) ReinstateDomain(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "reinstate", registrar, domain)
}

// VerificationCase is the answer of OpenVerificationCase.
type VerificationCase struct {
	Domain       string
	Opened       time.Time
	Deactivation time.Time
	Deletion     time.Time
}

// OpenVerificationCase opens a verification case on domain (POST /domain/verification/open). Each deadline is an
// RFC 3339 time or an offset such as "10d"; both empty selects the profile defaults. A second open yields an
// error carrying the server's 409 reason.
func (c *Client) OpenVerificationCase(ctx context.Context, registrar, domain, deactivation, deletion string) (VerificationCase, error) {
	b, err := json.Marshal(map[string]string{"registrar": registrar, "domain": domain, "deactivation": deactivation, "deletion": deletion})
	if err != nil {
		return VerificationCase{}, fmt.Errorf("admin: encode verification open: %w", err)
	}
	raw, err := c.do(ctx, http.MethodPost, "/domain/verification/open", nil, "application/json", b)
	if err != nil {
		return VerificationCase{}, err
	}
	var resp struct {
		Domain       string    `json:"domain"`
		Opened       time.Time `json:"opened"`
		Deactivation time.Time `json:"deactivation"`
		Deletion     time.Time `json:"deletion"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return VerificationCase{}, fmt.Errorf("admin: decode verification open response: %w", err)
	}
	return VerificationCase(resp), nil
}

// ReportVerificationCase closes the open case of domain as a success report (POST /domain/verification/report).
func (c *Client) ReportVerificationCase(ctx context.Context, registrar, domain string) error {
	return c.domainAction(ctx, "verification/report", registrar, domain)
}

// ApprovePending approves the pending action of domain (POST /pending/approve) and queues panData result 1 to the
// requester. registrar names the registry holding the pending action, i.e. the requester. Nothing pending yields an
// error carrying the server's 404 reason.
func (c *Client) ApprovePending(ctx context.Context, registrar, domain string) error {
	return c.pendingAction(ctx, "approve", registrar, domain)
}

// DenyPending drops the pending action of domain (POST /pending/deny) and queues panData result 0.
func (c *Client) DenyPending(ctx context.Context, registrar, domain string) error {
	return c.pendingAction(ctx, "deny", registrar, domain)
}

func (c *Client) pendingAction(ctx context.Context, action, registrar, domain string) error {
	b, err := json.Marshal(map[string]string{"registrar": registrar, "domain": domain})
	if err != nil {
		return fmt.Errorf("admin: encode %s: %w", action, err)
	}
	_, err = c.do(ctx, http.MethodPost, "/pending/"+action, nil, "application/json", b)
	return err
}

func (c *Client) domainAction(ctx context.Context, action, registrar, domain string) error {
	b, err := json.Marshal(map[string]string{"registrar": registrar, "domain": domain})
	if err != nil {
		return fmt.Errorf("admin: encode %s: %w", action, err)
	}
	_, err = c.do(ctx, http.MethodPost, "/domain/"+action, nil, "application/json", b)
	return err
}

// CleanupContacts deletes every contact no domain references (POST /contacts/cleanup) and returns the deleted ids
// per sponsoring registrar. A non-empty registrar limits the pass to that registrar; the result is an empty map
// when nothing was deleted. Statuses: 200 success, 409 when the server mode forbids it.
func (c *Client) CleanupContacts(ctx context.Context, registrar string) (map[string][]string, error) {
	body := map[string]string{}
	if registrar != "" {
		body["registrar"] = registrar
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("admin: encode cleanup: %w", err)
	}
	raw, err := c.do(ctx, http.MethodPost, "/contacts/cleanup", nil, "application/json", b)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Deleted map[string][]string `json:"deleted"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("admin: decode cleanup response: %w", err)
	}
	if resp.Deleted == nil {
		resp.Deleted = map[string][]string{}
	}
	return resp.Deleted, nil
}

// Faults returns the active fault profile as JSON (GET /faults).
func (c *Client) Faults(ctx context.Context) (json.RawMessage, error) {
	return c.doRaw(ctx, http.MethodGet, "/faults", nil, "", nil)
}

// SetFaults replaces the fault profile (PUT /faults); contentType "" means application/yaml.
func (c *Client) SetFaults(ctx context.Context, body []byte, contentType string) (json.RawMessage, error) {
	if contentType == "" {
		contentType = "application/yaml"
	}
	if body == nil {
		body = []byte{}
	}
	return c.doRaw(ctx, http.MethodPut, "/faults", nil, contentType, body)
}

// ClearFaults removes the fault profile (DELETE /faults).
func (c *Client) ClearFaults(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodDelete, "/faults", nil, "", nil)
	return err
}

// CA returns the generated CA certificate in PEM form (GET /ca.pem).
func (c *Client) CA(ctx context.Context) ([]byte, error) {
	return c.do(ctx, http.MethodGet, "/ca.pem", nil, "", nil)
}
