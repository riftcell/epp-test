//go:build unit

package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

type fakeController struct {
	calls []string
	err   error
	seed  *seed.Seed
}

var fakeNow = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func (f *fakeController) rec(s string) error { f.calls = append(f.calls, s); return f.err }
func (f *fakeController) Reset() error       { return f.rec("Reset") }
func (f *fakeController) ResetWithSeed(sd *seed.Seed) error {
	f.seed = sd
	return f.rec("ResetWithSeed")
}
func (f *fakeController) ProfileInfo() profile.Info {
	return profile.Info{Name: "nicat", Provenance: profile.Provenance, GuessRules: 0, Rules: 12}
}
func (f *fakeController) Metrics() []byte { return []byte("epp_mock_up 1\n") }
func (f *fakeController) Now() time.Time  { return fakeNow }
func (f *fakeController) AdvanceBy(s string) (time.Time, error) {
	return fakeNow, f.rec("AdvanceBy:" + s)
}
func (f *fakeController) SetClock(t time.Time) (time.Time, error) {
	return t, f.rec("SetClock:" + t.Format(time.RFC3339))
}
func (f *fakeController) State(r string) (*seed.Seed, error) {
	return &seed.Seed{Clock: &seed.ClockInfo{Now: "x"}}, f.rec("State:" + r)
}
func (f *fakeController) Enqueue(c, t, d string) (eppsim.EnqueuedMessage, error) {
	return eppsim.EnqueuedMessage{Registrar: c, ID: "7", QDate: fakeNow, Text: t}, f.rec("Enqueue:" + c + ":" + t + ":" + d)
}
func (f *fakeController) SetServerStatus(r, d, s string) error {
	return f.rec("SetServerStatus:" + r + ":" + d + ":" + s)
}
func (f *fakeController) ClearServerStatus(r, d, s string) error {
	return f.rec("ClearServerStatus:" + r + ":" + d + ":" + s)
}

func do(t *testing.T, h http.Handler, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthzOpenWithToken(t *testing.T) {
	h := New(&fakeController{}, Options{Token: "t0k"})
	rec := do(t, h, "GET", "/healthz", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"status":"ok"}`, rec.Body.String())
}

func TestAuth(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{Token: "t0k"})
	rec := do(t, h, "POST", "/reset", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, "Bearer", rec.Header().Get("WWW-Authenticate"))
	assert.JSONEq(t, `{"error":"unauthorized"}`, rec.Body.String())
	assert.Equal(t, http.StatusUnauthorized, do(t, h, "POST", "/reset", "", "Authorization", "Bearer wrong").Code)
	assert.Equal(t, http.StatusUnauthorized, do(t, h, "POST", "/reset", "", "Authorization", "t0k").Code)
	assert.Empty(t, f.calls)
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/reset", "", "Authorization", "Bearer t0k").Code)

	open := New(&fakeController{}, Options{})
	assert.Equal(t, http.StatusOK, do(t, open, "POST", "/reset", "").Code)
}

func TestReset(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/reset", "  \n")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"status":"reset","now":"2027-01-01T00:00:00Z"}`, rec.Body.String())
	assert.Equal(t, []string{"Reset"}, f.calls)

	f.calls = nil
	rec = do(t, h, "POST", "/reset", "domains:\n  - name: a.example\n    clID: reg-a\n")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"ResetWithSeed"}, f.calls)
	require.NotNil(t, f.seed)

	f.calls = nil
	rec = do(t, h, "POST", "/reset", "bogus: 1\n")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"invalid seed"`)
	assert.Contains(t, rec.Body.String(), `"details"`)
	assert.Empty(t, f.calls)

	f.err = &eppsim.SeedError{Err: errors.Join(errors.New("e1"), errors.New("e2"))}
	rec = do(t, h, "POST", "/reset", "contacts:\n  - id: c1\n    clID: r\n")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	var got struct {
		Details []string `json:"details"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, []string{"e1", "e2"}, got.Details)

	assert.Equal(t, http.StatusMethodNotAllowed, do(t, h, "GET", "/reset", "").Code)
}

func TestBodyTooLarge(t *testing.T) {
	h := New(&fakeController{}, Options{MaxBody: 16})
	rec := do(t, h, "POST", "/reset", strings.Repeat("a", 100))
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	rec = do(t, h, "POST", "/clock/set", `{"time":"`+strings.Repeat("a", 100)+`"}`)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
}

func TestClockAdvance(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/clock/advance", `{"duration":"36h"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"now":"2027-01-01T00:00:00Z"}`, rec.Body.String())
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/clock/advance?by=%2B1y", "").Code)
	assert.Equal(t, []string{"AdvanceBy:36h", "AdvanceBy:+1y"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/clock/advance", "").Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/clock/advance", `{"duration":"1h","x":1}`).Code)
}

func TestClockSet(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/clock/set", `{"time":"2027-01-01T00:00:00Z"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"SetClock:2027-01-01T00:00:00Z"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/clock/set", `{"time":"yesterday"}`).Code)
}

func TestState(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "GET", "/state?registrar=reg-a", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, []string{"State:reg-a"}, f.calls)
	assert.Contains(t, rec.Body.String(), `"clock"`)
}

func TestEnqueue(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"hello"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"registrar":"reg-a","id":"7","qDate":"2027-01-01T00:00:00Z","msg":"hello"}`, rec.Body.String())
	assert.Equal(t, []string{"Enqueue:reg-a:hello:"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/poll/enqueue", `{"msg":"hello"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/poll/enqueue", `{"registrar":"reg-a"}`).Code)
}

func TestStatus(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"set"}`).Code)
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"clear"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"toggle"}`).Code)
	assert.Equal(t, []string{"SetServerStatus::a.example:serverHold", "ClearServerStatus::a.example:serverHold"}, f.calls)
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"stateless", eppsim.ErrStateless, http.StatusConflict},
		{"connection", eppsim.ErrConnectionScope, http.StatusConflict},
		{"need registrar", eppsim.ErrNeedRegistrar, http.StatusBadRequest},
		{"negative", eppsim.ErrNegativeDuration, http.StatusBadRequest},
		{"offset", errors.New(`invalid offset x`), http.StatusBadRequest},
		{"not found", &store.Error{Kind: store.KindNotFound, Value: "a", Reason: "r"}, http.StatusNotFound},
		{"policy", &store.Error{Kind: store.KindPolicy}, http.StatusConflict},
		{"prohibited", &store.Error{Kind: store.KindProhibited}, http.StatusConflict},
		{"limit", &store.Error{Kind: store.KindLimit}, http.StatusConflict},
		{"missing", &store.Error{Kind: store.KindMissing}, http.StatusBadRequest},
		{"syntax", &store.Error{Kind: store.KindSyntax}, http.StatusBadRequest},
		{"other", errors.New("secret internal detail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := New(&fakeController{err: tc.err}, Options{})
			rec := do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"set"}`)
			assert.Equal(t, tc.want, rec.Code)
			if tc.want == http.StatusInternalServerError {
				assert.NotContains(t, rec.Body.String(), "secret")
			}
		})
	}
	h := New(&fakeController{err: &store.Error{Kind: store.KindLimit}}, Options{})
	rec := do(t, h, "POST", "/poll/enqueue", `{"registrar":"r","msg":"m"}`)
	assert.Contains(t, rec.Body.String(), "poll queue is full")
}

func TestValidateBind(t *testing.T) {
	for _, a := range []string{"127.0.0.1:8700", "localhost:8700", "[::1]:8700", "127.0.0.5:0"} {
		assert.NoError(t, ValidateBind(a, ""), a)
		assert.NoError(t, ValidateBind(a, "tok"), a)
	}
	for _, a := range []string{"0.0.0.0:8700", ":8700", "[::]:8700", "192.0.2.10:8700", "mock.internal:8700"} {
		err := ValidateBind(a, "")
		require.Error(t, err, a)
		assert.Contains(t, err.Error(), "--admin-token")
		assert.Contains(t, err.Error(), "EPP_MOCK_ADMIN_TOKEN")
		assert.NoError(t, ValidateBind(a, "s3cr3t-value"), a)
	}
	require.Error(t, ValidateBind("8700", ""))
	require.Error(t, ValidateBind("8700", "s3cr3t-value"))
}

func TestInfo(t *testing.T) {
	h := New(&fakeController{}, Options{Token: "t0k"})
	rec := do(t, h, "GET", "/info", "", "Authorization", "Bearer t0k")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"profile":"nicat","provenance":"documentation-based, not OT&E-verified","guess_rules":0,"rules":12}`, rec.Body.String())
	assert.Equal(t, http.StatusUnauthorized, do(t, h, "GET", "/info", "").Code)
}

func TestMetricsRoute(t *testing.T) {
	h := New(&fakeController{}, Options{Token: "tok"})
	rr := do(t, h, "GET", "/metrics", "", "Authorization", "Bearer tok")
	assert.Equal(t, 200, rr.Code)
	assert.Equal(t, "text/plain; version=0.0.4; charset=utf-8", rr.Header().Get("Content-Type"))
	assert.Equal(t, "epp_mock_up 1\n", rr.Body.String())
	assert.Equal(t, 401, do(t, h, "GET", "/metrics", "").Code)
	assert.Equal(t, 200, do(t, h, "GET", "/healthz", "").Code)
	assert.Equal(t, 405, do(t, h, "POST", "/metrics", "", "Authorization", "Bearer tok").Code)
}
