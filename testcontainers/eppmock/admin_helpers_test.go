package eppmock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type recorded struct {
	method, path, rawQuery, auth, body string
}

func adminServer(t *testing.T, status int, resp string) (*EPPContainer, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rec.method, rec.path, rec.rawQuery, rec.auth, rec.body = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(b)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return &EPPContainer{admin: true, adminToken: "tok", adminAddrOverride: srv.Listener.Addr().String()}, rec
}

func TestAdvance(t *testing.T) {
	c, rec := adminServer(t, 200, `{"now":"2030-01-02T12:00:00Z"}`)
	got, err := c.Advance(context.Background(), 36*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("now = %v", got)
	}
	if rec.method != "POST" || rec.path != "/clock/advance" || rec.auth != "Bearer tok" || rec.body != `{"duration":"36h0m0s"}` {
		t.Fatalf("bad request: %+v", rec)
	}
	if _, err := c.Advance(context.Background(), 0); err == nil {
		t.Fatal("want error for zero duration")
	}
}

func TestAdvanceByEscapesPlus(t *testing.T) {
	c, rec := adminServer(t, 200, `{"now":"2031-01-01T00:00:00Z"}`)
	if _, err := c.AdvanceBy(context.Background(), "+1y"); err != nil {
		t.Fatal(err)
	}
	if rec.rawQuery != "by=%2B1y" || rec.path != "/clock/advance" || rec.body != "" {
		t.Fatalf("bad request: %+v", rec)
	}
	if _, err := c.AdvanceBy(context.Background(), ""); err == nil {
		t.Fatal("want error for empty spec")
	}
}

func TestSetClock(t *testing.T) {
	c, rec := adminServer(t, 200, `{"now":"2030-01-01T00:00:00Z"}`)
	loc := time.FixedZone("x", 3600)
	if _, err := c.SetClock(context.Background(), time.Date(2030, 1, 1, 1, 0, 0, 0, loc)); err != nil {
		t.Fatal(err)
	}
	if rec.path != "/clock/set" || rec.body != `{"time":"2030-01-01T00:00:00Z"}` {
		t.Fatalf("bad request: %+v", rec)
	}
}

func TestEnqueue(t *testing.T) {
	c, rec := adminServer(t, 200, `{"registrar":"reg","id":"42","qDate":"x","msg":"hello"}`)
	id, err := c.Enqueue(context.Background(), "reg", "hello")
	if err != nil || id != "42" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if rec.path != "/poll/enqueue" || rec.method != "POST" {
		t.Fatalf("bad request: %+v", rec)
	}
	var in map[string]string
	if err := json.Unmarshal([]byte(rec.body), &in); err != nil || in["registrar"] != "reg" || in["msg"] != "hello" {
		t.Fatalf("body %q", rec.body)
	}
	rec.path = ""
	if _, err := c.Enqueue(context.Background(), "", "x"); err == nil || rec.path != "" {
		t.Fatalf("want local validation error, path=%q err=%v", rec.path, err)
	}
	if _, err := c.Enqueue(context.Background(), "x", ""); err == nil {
		t.Fatal("want error")
	}
}

func TestEnqueueNumericID(t *testing.T) {
	c, _ := adminServer(t, 200, `{"id":7}`)
	id, err := c.Enqueue(context.Background(), "r", "m")
	if err != nil || id != "7" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func TestRegistryState(t *testing.T) {
	c, rec := adminServer(t, 200, `{"domains":[]}`)
	raw, err := c.RegistryState(context.Background(), "reg")
	if err != nil || string(raw) != `{"domains":[]}` {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
	if rec.method != "GET" || rec.path != "/state" || rec.rawQuery != "registrar=reg" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}
	if _, err := c.RegistryState(context.Background(), ""); err != nil || rec.rawQuery != "" {
		t.Fatalf("query=%q err=%v", rec.rawQuery, err)
	}
}

func TestAdminErrorStatus(t *testing.T) {
	c, _ := adminServer(t, 400, `{"error":"nope"}`)
	_, err := c.Advance(context.Background(), time.Hour)
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"status 400", "nope"} {
		if !contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestResetUsesAdminDo(t *testing.T) {
	c, rec := adminServer(t, 200, `{}`)
	if err := c.Reset(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.method != "POST" || rec.path != "/reset" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}
}

func TestAdminHelpersNotEnabled(t *testing.T) {
	c := &EPPContainer{}
	ctx := context.Background()
	calls := map[string]func() error{
		"Advance":       func() error { _, err := c.Advance(ctx, time.Hour); return err },
		"AdvanceBy":     func() error { _, err := c.AdvanceBy(ctx, "+1y"); return err },
		"SetClock":      func() error { _, err := c.SetClock(ctx, time.Now()); return err },
		"Enqueue":       func() error { _, err := c.Enqueue(ctx, "r", "m"); return err },
		"RegistryState": func() error { _, err := c.RegistryState(ctx, "r"); return err },
		"Reset":         func() error { return c.Reset(ctx) },
	}
	for name, fn := range calls {
		err := fn()
		if !errors.Is(err, ErrAdminDisabled) || !errors.Is(err, ErrAdminNotEnabled) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
