package eppmock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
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

func TestEnqueueMessage(t *testing.T) {
	c, rec := adminServer(t, 200, `{"id":"9"}`)
	id, err := c.EnqueueMessage(context.Background(), adminclient.MessageSpec{Registrar: "reg", Msg: "m", Ext: "<e/>"})
	if err != nil || id != "9" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if rec.path != "/poll/enqueue" || rec.body != `{"registrar":"reg","msg":"m","ext":"\u003ce/\u003e"}` {
		t.Fatalf("bad request: %+v", rec)
	}
	rec.path = ""
	c.image, c.imageLabel, c.labelKnown = "img", "1.4.0", true
	if _, err := c.EnqueueMessage(context.Background(), adminclient.MessageSpec{Registrar: "reg", Msg: "m"}); !errors.Is(err, ErrImageTooOld) || rec.path != "" {
		t.Fatalf("gate err=%v rec=%+v", err, rec)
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

func TestPhase28Helpers(t *testing.T) {
	ctx := context.Background()
	c, rec := adminServer(t, 204, "")
	if err := c.ResetRegistrar(ctx, "reg-a"); err != nil {
		t.Fatal(err)
	}
	if rec.method != "POST" || rec.path != "/reset" || rec.rawQuery != "registrar=reg-a" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}
	if err := c.SetPassword(ctx, "reg-a", "pw"); err != nil {
		t.Fatal(err)
	}
	if rec.method != "PUT" || rec.path != "/auth/reg-a" || rec.body != `{"password":"pw"}` || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}

	c, rec = adminServer(t, 200, `{"now":"2030-01-02T12:00:00Z"}`)
	got, err := c.Settle(ctx)
	if err != nil || !got.Equal(time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("settle: %v %v", got, err)
	}
	if rec.method != "POST" || rec.path != "/settle" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}

	c, rec = adminServer(t, 200, `{"registrars":{"reg-a":{"logins":2,"logouts":1,"disconnects":0,"active":1}},"active":1}`)
	s, err := c.Sessions(ctx)
	if err != nil || s.Active != 1 || s.Registrars["reg-a"].Logins != 2 {
		t.Fatalf("sessions: %+v %v", s, err)
	}
	if rec.method != "GET" || rec.path != "/sessions" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}

	c, _ = adminServer(t, 409, "nope")
	if err := c.ResetRegistrar(ctx, "x"); err == nil || !strings.HasPrefix(err.Error(), "eppmock: ") {
		t.Fatalf("err = %v", err)
	}
}

func TestPendingActions(t *testing.T) {
	c, rec := adminServer(t, 200, `{"action":"ok"}`)
	ctx := context.Background()
	for action, fn := range map[string]func(context.Context, string, string) error{
		"approve": c.ApprovePending, "deny": c.DenyPending,
	} {
		if err := fn(ctx, "reg-a", "a.example"); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if rec.method != "POST" || rec.path != "/pending/"+action || rec.auth != "Bearer tok" || rec.body != `{"domain":"a.example","registrar":"reg-a"}` {
			t.Fatalf("%s: bad request: %+v", action, rec)
		}
	}
	rec.path = ""
	c.image, c.imageLabel, c.labelKnown = "img", "1.4.0", true
	for _, fn := range []func(context.Context, string, string) error{c.ApprovePending, c.DenyPending} {
		if err := fn(ctx, "reg-a", "a.example"); !errors.Is(err, ErrImageTooOld) || rec.path != "" {
			t.Fatalf("gate err=%v rec=%+v", err, rec)
		}
	}
	if err := (&EPPContainer{}).ApprovePending(ctx, "r", "d"); !errors.Is(err, ErrAdminDisabled) {
		t.Fatalf("err=%v", err)
	}
}

func TestDomainActions(t *testing.T) {
	c, rec := adminServer(t, 200, `{"action":"ok"}`)
	ctx := context.Background()
	for action, fn := range map[string]func(context.Context, string, string) error{
		"lock": c.LockDomain, "unlock": c.UnlockDomain, "suspend": c.SuspendDomain, "reinstate": c.ReinstateDomain,
	} {
		if err := fn(ctx, "reg-a", "a.example"); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if rec.method != "POST" || rec.path != "/domain/"+action || rec.auth != "Bearer tok" || rec.body != `{"domain":"a.example","registrar":"reg-a"}` {
			t.Fatalf("%s: bad request: %+v", action, rec)
		}
	}
	if err := c.LockDomain(ctx, "reg-a", ""); err == nil {
		t.Fatal("want error for empty domain")
	}
	rec.path = ""
	c.image, c.imageLabel, c.labelKnown = "img", "1.4.0", true
	for _, fn := range []func(context.Context, string, string) error{c.LockDomain, c.UnlockDomain, c.SuspendDomain, c.ReinstateDomain} {
		if err := fn(ctx, "reg-a", "a.example"); !errors.Is(err, ErrImageTooOld) || rec.path != "" {
			t.Fatalf("gate err=%v rec=%+v", err, rec)
		}
	}
	if err := (&EPPContainer{}).LockDomain(ctx, "r", "d"); !errors.Is(err, ErrAdminDisabled) {
		t.Fatalf("err=%v", err)
	}
}

func TestCleanupContacts(t *testing.T) {
	c, rec := adminServer(t, 200, `{"deleted":{"reg-a":["C1"]}}`)
	ctx := context.Background()
	got, err := c.CleanupContacts(ctx, "reg-a")
	if err != nil || len(got["reg-a"]) != 1 || got["reg-a"][0] != "C1" {
		t.Fatalf("got %v err %v", got, err)
	}
	if rec.method != "POST" || rec.path != "/contacts/cleanup" || rec.auth != "Bearer tok" || rec.body != `{"registrar":"reg-a"}` {
		t.Fatalf("bad request: %+v", rec)
	}
	rec.path = ""
	c.image, c.imageLabel, c.labelKnown = "img", "1.4.0", true
	if _, err := c.CleanupContacts(ctx, ""); !errors.Is(err, ErrImageTooOld) || rec.path != "" {
		t.Fatalf("gate err=%v rec=%+v", err, rec)
	}
	if _, err := (&EPPContainer{}).CleanupContacts(ctx, ""); !errors.Is(err, ErrAdminDisabled) {
		t.Fatalf("err=%v", err)
	}
}
