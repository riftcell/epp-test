//go:build unit

package admin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type seen struct{ method, path, query, ct, auth, body string }

func recorder(t *testing.T, status int, reply string) (*Client, *seen) {
	t.Helper()
	s := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*s = seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), string(b)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return New(strings.TrimPrefix(srv.URL, "http://"), "tok"), s
}

func TestRequests(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{"ok":1}`)
	require.Equal(t, 10e9, float64(c.HTTP.Timeout))

	require.NoError(t, c.Reset(ctx))
	require.Equal(t, seen{"POST", "/reset", "", "", "Bearer tok", ""}, *s)

	require.NoError(t, c.ResetWithSeed(ctx, []byte("a: b")))
	require.Equal(t, "application/yaml", s.ct)
	require.Equal(t, "a: b", s.body)

	_, err := c.AdvanceBy(ctx, "+1y")
	require.NoError(t, err)
	require.Equal(t, "by=%2B1y", s.query)

	_, err = c.SetClock(ctx, "2030-01-01T00:00:00Z")
	require.NoError(t, err)
	require.Equal(t, `{"time":"2030-01-01T00:00:00Z"}`, s.body)

	_, err = c.State(ctx, "r1")
	require.NoError(t, err)
	require.Equal(t, "registrar=r1", s.query)

	require.NoError(t, c.SetStatus(ctx, []byte(`{"domain":"a.de","status":"x"}`)))
	require.Contains(t, s.body, `"op":"set"`)
	require.NoError(t, c.ClearStatus(ctx, []byte(`{"domain":"a.de","status":"x"}`)))
	require.Contains(t, s.body, `"op":"clear"`)

	_, err = c.SetFaults(ctx, []byte("x: 1"), "")
	require.NoError(t, err)
	require.Equal(t, "PUT", s.method)
	require.Equal(t, "application/yaml", s.ct)
	require.NoError(t, c.ClearFaults(ctx))
	require.Equal(t, "DELETE", s.method)
	require.NoError(t, c.Healthz(ctx))
	_, err = c.Metrics(ctx)
	require.NoError(t, err)
	_, err = c.Info(ctx)
	require.NoError(t, err)
	_, err = c.Enqueue(ctx, []byte(`{}`))
	require.NoError(t, err)
	_, err = c.EnqueueMessage(ctx, MessageSpec{Registrar: "r", Msg: "m", Ext: "<e/>", QDate: "-1h"})
	require.NoError(t, err)
	require.Equal(t, "/poll/enqueue", s.path)
	require.JSONEq(t, `{"registrar":"r","msg":"m","ext":"<e/>","qDate":"-1h"}`, s.body)
	_, err = c.Faults(ctx)
	require.NoError(t, err)
	b, err := c.CA(ctx)
	require.NoError(t, err)
	require.Equal(t, `{"ok":1}`, string(b))
}

func TestErrorTruncation(t *testing.T) {
	c, _ := recorder(t, 500, strings.Repeat("x", 2000))
	err := c.Reset(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "status 500")
	require.Less(t, len(err.Error()), 700)
}

func TestNewRequests(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{"ok":1}`)
	require.NoError(t, c.ResetRegistrar(ctx, "reg-a"))
	require.Equal(t, seen{"POST", "/reset", "registrar=reg-a", "", "Bearer tok", ""}, *s)
	_, err := c.Settle(ctx)
	require.NoError(t, err)
	require.Equal(t, "POST", s.method)
	require.Equal(t, "/settle", s.path)
	raw, err := c.Sessions(ctx)
	require.NoError(t, err)
	require.Equal(t, `{"ok":1}`, string(raw))
	require.Equal(t, "GET /sessions", s.method+" "+s.path)
	require.NoError(t, c.SetPassword(ctx, "reg/a", "pw"))
	require.Equal(t, "PUT", s.method)
	require.Equal(t, "application/json", s.ct)
	require.Equal(t, `{"password":"pw"}`, s.body)

	c2, _ := recorder(t, 409, "mode forbids")
	err = c2.ResetRegistrar(ctx, "x")
	require.ErrorContains(t, err, "mode forbids")
	err = c2.SetPassword(ctx, "x", "secret-pw")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret-pw")
}

func TestPendingActions(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{}`)
	for action, fn := range map[string]func(context.Context, string, string) error{
		"approve": c.ApprovePending, "deny": c.DenyPending,
	} {
		require.NoError(t, fn(ctx, "reg-a", "a.example"))
		require.Equal(t, seen{"POST", "/pending/" + action, "", "application/json", "Bearer tok", `{"domain":"a.example","registrar":"reg-a"}`}, *s)
	}
	c, _ = recorder(t, 404, `{"error":"no pending action: a.example"}`)
	err := c.ApprovePending(ctx, "reg-a", "a.example")
	require.Error(t, err)
	require.Contains(t, err.Error(), "no pending action")
}

func TestDomainActions(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{}`)
	for action, fn := range map[string]func(context.Context, string, string) error{
		"lock": c.LockDomain, "unlock": c.UnlockDomain, "suspend": c.SuspendDomain, "reinstate": c.ReinstateDomain,
	} {
		require.NoError(t, fn(ctx, "reg-a", "a.example"))
		require.Equal(t, seen{"POST", "/domain/" + action, "", "application/json", "Bearer tok", `{"domain":"a.example","registrar":"reg-a"}`}, *s)
	}
	c, _ = recorder(t, 409, `{"error":"domain is already registry locked: a.example"}`)
	err := c.LockDomain(ctx, "reg-a", "a.example")
	require.Error(t, err)
	require.Contains(t, err.Error(), "already")
}

func TestCleanupContacts(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{"deleted":{"reg-a":["C1","C2"]}}`)
	got, err := c.CleanupContacts(ctx, "reg-a")
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"reg-a": {"C1", "C2"}}, got)
	require.Equal(t, seen{"POST", "/contacts/cleanup", "", "application/json", "Bearer tok", `{"registrar":"reg-a"}`}, *s)

	c, s = recorder(t, 200, `{"deleted":{}}`)
	got, err = c.CleanupContacts(ctx, "")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, got)
	require.Equal(t, `{}`, s.body)

	c, _ = recorder(t, 409, `{"error":"mode forbids"}`)
	_, err = c.CleanupContacts(ctx, "")
	require.ErrorContains(t, err, "mode forbids")
}

func TestSetPolicy(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{}`)
	require.NoError(t, c.SetPolicy(ctx, []string{"ns.bad.example"}, nil))
	require.Equal(t, seen{"PUT", "/policy", "", "application/json", "Bearer tok", `{"failing_nameservers":["ns.bad.example"]}`}, *s)
	c, _ = recorder(t, 400, `{"error":"invalid JSON body"}`)
	require.ErrorContains(t, c.SetPolicy(ctx, nil, nil), "invalid JSON body")
}

func TestRRIAuthInfo2(t *testing.T) {
	ctx := context.Background()
	c, s := recorder(t, 200, `{"code":"Abc","expires":"2027-01-31T00:00:00Z"}`)
	got, err := c.RRIAuthInfo2(ctx, "example.de")
	require.NoError(t, err)
	require.Equal(t, "GET", s.method)
	require.Equal(t, "/domains/example.de/authinfo2", s.path)
	require.Equal(t, "Bearer tok", s.auth)
	require.Equal(t, "Abc", got.Code)
	require.Equal(t, 2027, got.Expires.Year())

	c, _ = recorder(t, 404, `{"error":"no AuthInfo2 for domain"}`)
	_, err = c.RRIAuthInfo2(ctx, "x.de")
	require.ErrorIs(t, err, ErrAuthInfo2NotFound)

	c, _ = recorder(t, 500, `boom`)
	_, err = c.RRIAuthInfo2(ctx, "x.de")
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrAuthInfo2NotFound)

	c, _ = recorder(t, 200, `not json`)
	_, err = c.RRIAuthInfo2(ctx, "x.de")
	require.Error(t, err)
}
