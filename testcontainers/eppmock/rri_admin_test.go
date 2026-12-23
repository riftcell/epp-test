package eppmock

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func rriAdminServer(t *testing.T, resp string) (*RRIContainer, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rec.method, rec.path, rec.rawQuery, rec.auth, rec.body = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(b)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return &RRIContainer{admin: true, adminToken: "tok", adminAddrOverride: srv.Listener.Addr().String()}, rec
}

func TestRRIAdminHelpers(t *testing.T) {
	ctx := context.Background()
	c, rec := rriAdminServer(t, `{"now":"2030-01-02T12:00:00Z"}`)

	if err := c.SetPolicy(ctx, []string{"ns.bad.de"}, []string{"bad.de"}); err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodPut || rec.path != "/policy" || rec.auth != "Bearer tok" || !strings.Contains(rec.body, "ns.bad.de") {
		t.Errorf("policy: %+v", rec)
	}
	if err := c.Reset(ctx); err != nil || rec.method != http.MethodPost || rec.path != "/reset" || rec.auth != "Bearer tok" {
		t.Errorf("reset: %v %+v", err, rec)
	}
	if err := c.ResetWithSeed(ctx, []byte("a: b")); err != nil || rec.path != "/reset" || rec.body != "a: b" {
		t.Errorf("reset seed: %v %+v", err, rec)
	}
	now, err := c.AdvanceBy(ctx, "36h")
	if err != nil || rec.path != "/clock/advance" || rec.rawQuery != "by=36h" || !now.Equal(time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("advance: %v %v %+v", now, err, rec)
	}
	if _, err := c.AdvanceBy(ctx, ""); err == nil {
		t.Error("empty spec accepted")
	}
	if _, err := c.RegistryState(ctx); err != nil || rec.method != http.MethodGet || rec.path != "/state" || rec.auth != "Bearer tok" {
		t.Errorf("state: %v %+v", err, rec)
	}
}

func TestRRIAdminDisabled(t *testing.T) {
	c := &RRIContainer{}
	if err := c.Reset(context.Background()); !errors.Is(err, ErrAdminNotEnabled) {
		t.Fatalf("err = %v", err)
	}
}

func TestRRIAuthInfo2Helper(t *testing.T) {
	ctx := context.Background()
	c, rec := rriAdminServer(t, `{"code":"Abc123","expires":"2027-01-31T00:00:00Z"}`)
	ai, err := c.AuthInfo2(ctx, "example.de")
	if err != nil || ai.Code != "Abc123" || rec.method != http.MethodGet || rec.path != "/domains/example.de/authinfo2" || rec.auth != "Bearer tok" {
		t.Errorf("authinfo2: %+v %v %+v", ai, err, rec)
	}
}

func TestRRIMetricsLatencyHelpers(t *testing.T) {
	ctx := context.Background()
	body := "rri_mock_command_duration_seconds_count{action=\"CHPROV\",result=\"success\"} 3\nrri_mock_command_duration_seconds_sum{action=\"CHPROV\",result=\"success\"} 0.01\n"
	c, rec := rriAdminServer(t, body)
	raw, err := c.Metrics(ctx)
	if err != nil || string(raw) != body || rec.path != "/metrics" {
		t.Errorf("metrics: %v %+v", err, rec)
	}
	snap, err := c.Latency(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := snap.Find("CHPROV", "success"); !ok || s.Count != 3 {
		t.Errorf("latency: %+v", snap)
	}
}

func TestRRINewHelpersGatedAndDisabled(t *testing.T) {
	ctx := context.Background()
	c := &RRIContainer{}
	if _, err := c.AuthInfo2(ctx, "a.de"); !errors.Is(err, ErrAdminNotEnabled) {
		t.Errorf("authinfo2 disabled: %v", err)
	}
	if _, err := c.Metrics(ctx); !errors.Is(err, ErrAdminNotEnabled) {
		t.Errorf("metrics disabled: %v", err)
	}
	if _, err := c.Latency(ctx); !errors.Is(err, ErrAdminNotEnabled) {
		t.Errorf("latency disabled: %v", err)
	}
	old, _ := rriAdminServer(t, "{}")
	old.image, old.imageLabel, old.labelKnown = "riftcell/epp-mock:v1.4.0", "1.4.0", true
	if _, err := old.AuthInfo2(ctx, "a.de"); !errors.Is(err, ErrImageTooOld) {
		t.Errorf("authinfo2 old: %v", err)
	}
	if _, err := old.Metrics(ctx); !errors.Is(err, ErrImageTooOld) {
		t.Errorf("metrics old: %v", err)
	}
	if _, err := old.Latency(ctx); !errors.Is(err, ErrImageTooOld) {
		t.Errorf("latency old: %v", err)
	}
}
