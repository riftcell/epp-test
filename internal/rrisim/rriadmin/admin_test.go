//go:build unit

package rriadmin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/adminhttp"
	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/rrisim"
)

const tok = "s3cret"

func newSrv(t *testing.T) (*httptest.Server, *rrisim.Registry) {
	t.Helper()
	reg := rrisim.New(rrisim.Config{Clock: simtime.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))})
	srv := httptest.NewServer(New(reg, adminhttp.Options{Token: tok, Logf: t.Logf}))
	t.Cleanup(srv.Close)
	return srv, reg
}

func do(t *testing.T, srv *httptest.Server, method, path, body string, auth bool) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	if auth {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(b)
}

func TestAuth(t *testing.T) {
	srv, _ := newSrv(t)
	code, _ := do(t, srv, "GET", "/healthz", "", false)
	assert.Equal(t, 200, code)
	for _, rt := range []string{"POST /reset", "GET /state", "POST /clock/advance", "POST /clock/set", "POST /settle", "PUT /policy"} {
		m, p, _ := strings.Cut(rt, " ")
		code, body := do(t, srv, m, p, "", false)
		assert.Equal(t, 401, code, rt)
		assert.Contains(t, body, "error")
	}
}

func TestReset(t *testing.T) {
	srv, _ := newSrv(t)
	code, body := do(t, srv, "POST", "/reset", "", true)
	assert.Equal(t, 200, code)
	assert.Contains(t, body, `"status": "reset"`)
	code, body = do(t, srv, "POST", "/reset?registrar=X", "", true)
	assert.Equal(t, 400, code)
	assert.Contains(t, body, "per-registrar reset is not supported by the RRI mock: reset is global")
	code, body = do(t, srv, "POST", "/reset", "version: 99\n", true)
	assert.Equal(t, 400, code)
	assert.Contains(t, body, "invalid seed")
	assert.Contains(t, body, "details")
}

func TestStateRoundTripOverHTTP(t *testing.T) {
	srv, _ := newSrv(t)
	seedYAML := "version: 1\ncontacts:\n  - handle: DENIC-1000001-ORG\n    regacc: acc1\n    type: ORG\n    name: Example GmbH\n    address: [Main 1]\n    postalcode: \"10115\"\n    city: Berlin\n    countrycode: DE\n    email: [a@example.de]\n"
	code, body := do(t, srv, "POST", "/reset", seedYAML, true)
	require.Equal(t, 200, code, body)
	code, first := do(t, srv, "GET", "/state", "", true)
	require.Equal(t, 200, code)
	require.Contains(t, first, "DENIC-1000001-ORG")
	code, body = do(t, srv, "POST", "/reset", first, true)
	require.Equal(t, 200, code, body)
	code, second := do(t, srv, "GET", "/state", "", true)
	require.Equal(t, 200, code)
	assert.JSONEq(t, first, second)
}

func TestClockAndSettle(t *testing.T) {
	srv, reg := newSrv(t)
	start := reg.Now()
	code, body := do(t, srv, "POST", "/clock/advance", `{"duration":"36h"}`, true)
	require.Equal(t, 200, code, body)
	assert.Equal(t, start.Add(36*time.Hour).Format(time.RFC3339), reg.Now().Format(time.RFC3339))
	code, _ = do(t, srv, "POST", "/clock/advance?by=%2B1y", "", true)
	assert.Equal(t, 200, code)
	code, _ = do(t, srv, "POST", "/clock/advance?by=bogus", "", true)
	assert.Equal(t, 400, code)
	code, _ = do(t, srv, "POST", "/clock/advance", `{"duration":"-1h"}`, true)
	assert.Equal(t, 400, code)
	code, body = do(t, srv, "POST", "/clock/set", `{"time":"2027-03-01T00:00:00Z"}`, true)
	require.Equal(t, 200, code, body)
	assert.Contains(t, body, "2027-03-01T00:00:00Z")
	code, body = do(t, srv, "POST", "/settle", "", true)
	assert.Equal(t, 200, code)
	assert.Contains(t, body, `"now"`)
}

func TestPolicy(t *testing.T) {
	srv, reg := newSrv(t)
	code, body := do(t, srv, "PUT", "/policy", `{"failing_nameservers":["ns.bad.example"],"failing_domains":["x.de"]}`, true)
	require.Equal(t, 200, code, body)
	var p policyBody
	require.NoError(t, json.Unmarshal([]byte(body), &p))
	assert.Equal(t, []string{"ns.bad.example"}, p.FailingNameservers)
	assert.Equal(t, []string{"x.de"}, p.FailingDomains)
	code, _ = do(t, srv, "PUT", "/policy", `{"bogus":1}`, true)
	assert.Equal(t, 400, code)
	code, _ = do(t, srv, "PUT", "/policy", `{"failing_domains":["y.de"]}`, true)
	assert.Equal(t, 200, code)
	assert.Empty(t, reg.Policy().FailingNameservers)
	assert.Equal(t, []string{"y.de"}, reg.Policy().FailingDomains)
}

func TestRoutesOrder(t *testing.T) {
	assert.Equal(t, []string{"GET /healthz", "POST /reset", "GET /state", "POST /clock/advance", "POST /clock/set", "POST /settle", "PUT /policy", "GET /metrics", "GET /domains/{name}/authinfo2"}, Routes())
}

func TestNoEPPSimInGraph(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-tags", "unit", "github.com/riftcell/epp-test/internal/rrisim/rriadmin").Output()
	require.NoError(t, err)
	for _, dep := range strings.Fields(string(out)) {
		assert.NotEqual(t, "github.com/riftcell/epp-test/internal/eppsim", dep)
		assert.False(t, strings.HasPrefix(dep, "github.com/riftcell/epp-test/pkg/epp/"), dep)
	}
}

type metricsCtl struct{ *rrisim.Registry }

func (metricsCtl) MetricsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("rri_mock_up 1\n")) })
}

func TestMetricsRoute(t *testing.T) {
	srv, _ := newSrv(t)
	code, _ := do(t, srv, "GET", "/metrics", "", true)
	assert.Equal(t, http.StatusNotFound, code, "no MetricsSource")

	reg := rrisim.New(rrisim.Config{Clock: simtime.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))})
	ms := httptest.NewServer(New(metricsCtl{reg}, adminhttp.Options{Token: tok, Logf: t.Logf}))
	t.Cleanup(ms.Close)
	code, body := do(t, ms, "GET", "/metrics", "", true)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "rri_mock_up")
	code, _ = do(t, ms, "GET", "/metrics", "", false)
	assert.Equal(t, http.StatusUnauthorized, code)
}

type fakeAI struct {
	*rrisim.Registry
}

func (fakeAI) AuthInfo2Of(domain string) (string, time.Time, bool) {
	if strings.EqualFold(domain, "example.de") {
		return "Abc123", time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), true
	}
	return "", time.Time{}, false
}

func TestAuthInfo2Route(t *testing.T) {
	reg := rrisim.New(rrisim.Config{Clock: simtime.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))})
	srv := httptest.NewServer(New(fakeAI{reg}, adminhttp.Options{Token: tok, Logf: t.Logf}))
	t.Cleanup(srv.Close)
	code, body := do(t, srv, "GET", "/domains/EXAMPLE.de/authinfo2", "", true)
	require.Equal(t, 200, code, body)
	var got map[string]string
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	assert.Equal(t, "Abc123", got["code"])
	assert.Equal(t, "2027-01-31T00:00:00Z", got["expires"])
	code, body = do(t, srv, "GET", "/domains/other.de/authinfo2", "", true)
	assert.Equal(t, 404, code)
	assert.Contains(t, body, "error")
	code, _ = do(t, srv, "GET", "/domains/example.de/authinfo2", "", false)
	assert.Equal(t, 401, code)
}

func TestAuthInfo2RouteRegistry(t *testing.T) {
	srv, _ := newSrv(t)
	code, _ := do(t, srv, "GET", "/domains/nothing.de/authinfo2", "", true)
	assert.Equal(t, 404, code)
}
