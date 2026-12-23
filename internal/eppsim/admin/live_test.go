//go:build unit

package admin_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
)

const liveSeed = `
contacts:
  - id: con1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max Mustermann
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
hosts:
  - name: ns1.a.example
    clID: reg-a
    addrs: ["192.0.2.1"]
domains:
  - name: a.example
    clID: reg-a
    registrant: con1
    authInfo: "********"
    contacts:
      - type: admin
        id: con1
    ns: [ns1.a.example]
  - name: b.example
    clID: reg-a
    registrant: con1
`

const newSeedJSON = `{"contacts":[{"id":"new1","clID":"reg-a","postalInfo":[{"type":"int","name":"N","addr":{"city":"Bonn","cc":"DE"}}],"email":"n@example.com"}],
"domains":[{"name":"fresh.example","clID":"reg-a","registrant":"new1"}]}`

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func newSim(t *testing.T, cfg eppsim.Config) *eppsim.Server {
	t.Helper()
	cfg.ClockStart = start
	if cfg.Mode != eppsim.ModeStateless {
		sd, err := seed.Parse("live", []byte(liveSeed))
		require.NoError(t, err)
		cfg.Seed = sd
	}
	srv, err := eppsim.NewServer(cfg)
	require.NoError(t, err)
	return srv
}

func randToken(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return hex.EncodeToString(b)
}

type client struct {
	t     *testing.T
	base  string
	token string
	hc    *http.Client
}

func startAdmin(t *testing.T, srv *eppsim.Server, token string) *client {
	t.Helper()
	a, err := admin.Start("127.0.0.1:0", srv, admin.Options{Token: token})
	require.NoError(t, err)
	tr := &http.Transport{}
	hc := &http.Client{Transport: tr}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		assert.NoError(t, a.Shutdown(ctx))
	})
	return &client{t: t, base: "http://" + a.Addr(), token: token, hc: hc}
}

func (c *client) do(method, path, body string) (int, string) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+path, strings.NewReader(body))
	require.NoError(c.t, err)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req)
	require.NoError(c.t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	require.NoError(c.t, err)
	return resp.StatusCode, string(b)
}

func TestLiveResetAdvanceState(t *testing.T) {
	tok := randToken(t)
	c := startAdmin(t, newSim(t, eppsim.Config{}), tok)

	// healthz needs no header
	resp, err := c.hc.Get(c.base + "/healthz") //nolint:noctx // test
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// no header on a protected route
	resp, err = c.hc.Post(c.base+"/reset", "application/json", nil) //nolint:noctx // test
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	code, body := c.do("POST", "/clock/advance", `{"duration":"+1y"}`)
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, `{"now":"2027-01-01T00:00:00Z"}`, body)

	code, body = c.do("GET", "/state", "")
	require.Equal(t, http.StatusOK, code, body)
	var st seed.Seed
	require.NoError(t, json.Unmarshal([]byte(body), &st))
	require.NotNil(t, st.Clock)
	assert.Equal(t, "2027-01-01T00:00:00Z", st.Clock.Now)
	require.NotEmpty(t, st.Domains)
	for _, d := range st.Domains {
		assert.Equal(t, "********", d.AuthInfo)
	}
	for _, ct := range st.Contacts {
		assert.Equal(t, "********", ct.AuthInfo)
	}
	assert.Contains(t, body, `"********"`)
	assert.NotContains(t, body, "s3cretAuth")

	code, body = c.do("POST", "/reset", "")
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, "2026-01-01T00:00:00Z")
}

func TestLiveResetWithSeedBody(t *testing.T) {
	c := startAdmin(t, newSim(t, eppsim.Config{}), randToken(t))
	_, before := c.do("GET", "/state", "")

	code, body := c.do("POST", "/reset", "domains:\n  - name: x.example\n    clID: reg-a\n    registrant: nobody\n")
	assert.Equal(t, http.StatusBadRequest, code, body)
	assert.Contains(t, body, "registrant")
	_, after := c.do("GET", "/state", "")
	assert.JSONEq(t, before, after)

	code, body = c.do("POST", "/reset", newSeedJSON)
	require.Equal(t, http.StatusOK, code, body)
	_, st := c.do("GET", "/state", "")
	assert.Contains(t, st, "fresh.example")
	assert.NotContains(t, st, "a.example")
	assert.NotContains(t, st, "con1")

	// the uploaded seed is now the baseline
	code, body = c.do("POST", "/reset", "")
	require.Equal(t, http.StatusOK, code, body)
	_, st = c.do("GET", "/state", "")
	assert.Contains(t, st, "fresh.example")
	assert.NotContains(t, st, "a.example")
}

func maskAuth(t *testing.T, body string) string {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &m))
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if k == "authInfo" {
					x[k] = "MASK"
				} else {
					walk(e)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(m)
	out, err := json.Marshal(m)
	require.NoError(t, err)
	return string(out)
}

func TestLiveStateRoundTrip(t *testing.T) {
	c := startAdmin(t, newSim(t, eppsim.Config{}), randToken(t))
	code, first := c.do("GET", "/state", "")
	require.Equal(t, http.StatusOK, code)
	code, body := c.do("POST", "/reset", first)
	require.Equal(t, http.StatusOK, code, body)
	code, second := c.do("GET", "/state", "")
	require.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, maskAuth(t, first), maskAuth(t, second))
}

func TestLiveEnqueueAndStatus(t *testing.T) {
	c := startAdmin(t, newSim(t, eppsim.Config{}), randToken(t))

	code, body := c.do("POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"hi"}`)
	require.Equal(t, http.StatusOK, code, body)
	var m map[string]string
	require.NoError(t, json.Unmarshal([]byte(body), &m))
	assert.Equal(t, "reg-a", m["registrar"])
	assert.Equal(t, "hi", m["msg"])
	assert.NotEmpty(t, m["id"])

	set := `{"domain":"a.example","status":"serverHold","op":"set"}`
	code, body = c.do("POST", "/status", set)
	assert.Equal(t, http.StatusOK, code, body)
	code, _ = c.do("POST", "/status", set)
	assert.Equal(t, http.StatusConflict, code)
	code, body = c.do("POST", "/status", `{"domain":"a.example","status":"serverHold","op":"clear"}`)
	assert.Equal(t, http.StatusOK, code, body)
	code, _ = c.do("POST", "/status", `{"domain":"nope.example","status":"serverHold","op":"set"}`)
	assert.Equal(t, http.StatusNotFound, code)
}

func TestLiveEnqueuePayload(t *testing.T) {
	c := startAdmin(t, newSim(t, eppsim.Config{}), randToken(t))

	code, body := c.do("POST", "/poll/enqueue",
		`{"registrar":"reg-a","msg":"hi","ext":"<x:n xmlns:x=\"urn:e\">v</x:n>","qDate":"-1h"}`)
	require.Equal(t, http.StatusOK, code, body)
	var m map[string]string
	require.NoError(t, json.Unmarshal([]byte(body), &m))
	assert.Equal(t, "hi", m["msg"])

	code, body = c.do("POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"hi","ext":"<a:b/>"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "invalid message XML")
}

func TestLiveStatelessAnd409(t *testing.T) {
	c := startAdmin(t, newSim(t, eppsim.Config{Mode: eppsim.ModeStateless}), "")
	code, _ := c.do("GET", "/healthz", "")
	assert.Equal(t, http.StatusOK, code)
	code, body := c.do("POST", "/reset", "")
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "stateful")
	code, _ = c.do("GET", "/state", "")
	assert.Equal(t, http.StatusConflict, code)

	c = startAdmin(t, newSim(t, eppsim.Config{StateScope: eppsim.ScopeConnection}), "")
	code, _ = c.do("POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"hi"}`)
	assert.Equal(t, http.StatusConflict, code)
	code, body = c.do("GET", "/state", "")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"clock"`)
	assert.NotContains(t, body, "a.example")

	c = startAdmin(t, newSim(t, eppsim.Config{StateScope: eppsim.ScopeRegistrar}), "")
	code, _ = c.do("GET", "/state", "")
	assert.Equal(t, http.StatusBadRequest, code)
	code, body = c.do("GET", "/state?registrar=reg-a", "")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "a.example")
}

func TestLiveNoTokenLoopback(t *testing.T) {
	srv := newSim(t, eppsim.Config{})
	c := startAdmin(t, srv, "")
	code, body := c.do("POST", "/reset", "")
	assert.Equal(t, http.StatusOK, code, body)

	a, err := admin.Start("0.0.0.0:0", srv, admin.Options{})
	require.Error(t, err)
	assert.Nil(t, a)
}

func TestListenBindsAndServeAnswers(t *testing.T) {
	ln, err := admin.Listen("127.0.0.1:0", "")
	require.NoError(t, err)
	srv, err := eppsim.NewServer(eppsim.Config{})
	require.NoError(t, err)
	s := admin.Serve(ln, srv, admin.Options{})
	tr := &http.Transport{}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		_ = s.Shutdown(context.Background())
	})
	resp, err := (&http.Client{Transport: tr}).Get("http://" + s.Addr() + "/healthz") //nolint:noctx // test against local listener
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestListenOccupiedAddressFails(t *testing.T) {
	ln, err := admin.Listen("127.0.0.1:0", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	_, err = admin.Listen(ln.Addr().String(), "")
	require.Error(t, err)
}

func TestListenNonLoopbackNeedsToken(t *testing.T) {
	_, err := admin.Listen("0.0.0.0:0", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "EPP_MOCK_ADMIN_TOKEN")
}
