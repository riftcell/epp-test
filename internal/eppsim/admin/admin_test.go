//go:build unit

package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/metrics"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
	"github.com/riftcell/epp-test/pkg/fault"
)

type fakeController struct {
	calls   []string
	err     error
	seed    *seed.Seed
	prof    fault.FaultProfile
	cleanup map[string][]string
}

func (f *fakeController) FaultProfile() fault.FaultProfile { return f.prof }
func (f *fakeController) SetFaultProfile(p fault.FaultProfile) error {
	f.prof = p
	return f.rec("SetFaultProfile")
}
func (f *fakeController) ClearFaultProfile() { f.prof = fault.FaultProfile{} }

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
func (f *fakeController) EnqueueMessage(sp eppsim.MessageSpec) (eppsim.EnqueuedMessage, error) {
	return eppsim.EnqueuedMessage{Registrar: sp.Registrar, ID: "7", QDate: fakeNow, Text: sp.Msg},
		f.rec("EnqueueMessage:" + sp.Registrar + ":" + sp.Msg + ":" + sp.ResData + ":" + sp.Ext)
}
func (f *fakeController) SetServerStatus(r, d, s string) error {
	return f.rec("SetServerStatus:" + r + ":" + d + ":" + s)
}
func (f *fakeController) ClearServerStatus(r, d, s string) error {
	return f.rec("ClearServerStatus:" + r + ":" + d + ":" + s)
}

func (f *fakeController) LockDomain(r, d string) error   { return f.rec("LockDomain:" + r + ":" + d) }
func (f *fakeController) UnlockDomain(r, d string) error { return f.rec("UnlockDomain:" + r + ":" + d) }
func (f *fakeController) SuspendDomain(r, d string) error {
	return f.rec("SuspendDomain:" + r + ":" + d)
}
func (f *fakeController) ReinstateDomain(r, d string) error {
	return f.rec("ReinstateDomain:" + r + ":" + d)
}

func (f *fakeController) OpenVerificationCase(r, d string, da, de store.CaseDeadline) (store.VerificationCase, error) {
	err := f.rec(fmt.Sprintf("OpenVerificationCase:%s:%s:%v/%v:%v/%v", r, d, da.After, da.At.UTC().Format(time.RFC3339), de.After, de.At.UTC().Format(time.RFC3339)))
	return store.VerificationCase{Opened: fakeNow, Deactivate: fakeNow.Add(24 * time.Hour), Delete: fakeNow.Add(48 * time.Hour)}, err
}
func (f *fakeController) ReportVerificationCase(r, d string) error {
	return f.rec("ReportVerificationCase:" + r + ":" + d)
}

func (f *fakeController) ApprovePending(r, d string) error {
	return f.rec("ApprovePending:" + r + ":" + d)
}
func (f *fakeController) DenyPending(r, d string) error { return f.rec("DenyPending:" + r + ":" + d) }

func (f *fakeController) CleanupContacts(r string) (map[string][]string, error) {
	err := f.rec("CleanupContacts:" + r)
	if f.cleanup != nil {
		return f.cleanup, err
	}
	return nil, err
}

func (f *fakeController) ResetRegistrar(c string) error { return f.rec("ResetRegistrar:" + c) }
func (f *fakeController) Settle() error                 { return f.rec("Settle") }
func (f *fakeController) Sessions() eppsim.SessionInfo  { return eppsim.SessionInfo{} }
func (f *fakeController) SetPassword(c, pw string) error {
	f.calls = append(f.calls, "SetPassword:"+c+":"+pw)
	return f.err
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
	assert.Equal(t, []string{"EnqueueMessage:reg-a:hello::"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/poll/enqueue", `{"msg":"hello"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/poll/enqueue", `{"registrar":"reg-a"}`).Code)
}

func TestEnqueuePayload(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/poll/enqueue",
		`{"registrar":"reg-a","msg":"m","resData":"<r/>","ext":"<e/>","qDate":"-1h","transfer":{"name":"a.example"},"panData":{"name":"a.example","result":true}}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"registrar":"reg-a","id":"7","qDate":"2027-01-01T00:00:00Z","msg":"m"}`, rec.Body.String())
	assert.Equal(t, []string{"EnqueueMessage:reg-a:m:<r/>:<e/>"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"m","bogus":1}`).Code)
}

func TestStatus(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"set"}`).Code)
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"clear"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/status", `{"domain":"a.example","status":"serverHold","op":"toggle"}`).Code)
	assert.Equal(t, []string{"SetServerStatus::a.example:serverHold", "ClearServerStatus::a.example:serverHold"}, f.calls)
}

func TestDomainActions(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	for _, a := range []string{"lock", "unlock", "suspend", "reinstate"} {
		rec := do(t, h, "POST", "/domain/"+a, `{"registrar":"reg-a","domain":"a.example"}`)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"registrar":"reg-a","domain":"a.example","action":"`+a+`"}`, rec.Body.String())
	}
	assert.Equal(t, []string{"LockDomain:reg-a:a.example", "UnlockDomain:reg-a:a.example", "SuspendDomain:reg-a:a.example", "ReinstateDomain:reg-a:a.example"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/domain/lock", `{"registrar":"reg-a"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/domain/lock", `{"domain":"a.example","bogus":1}`).Code)
}

func TestPendingRoutes(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	for _, a := range []string{"approve", "deny"} {
		rec := do(t, h, "POST", "/pending/"+a, `{"registrar":"reg-a","domain":"a.example"}`)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"registrar":"reg-a","domain":"a.example","action":"`+a+`"}`, rec.Body.String())
		assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/pending/"+a, `{"registrar":"reg-a"}`).Code)
	}
	assert.Equal(t, []string{"ApprovePending:reg-a:a.example", "DenyPending:reg-a:a.example"}, f.calls)
}

func TestCleanupContactsRoute(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/contacts/cleanup", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"deleted":{}}`, rec.Body.String())
	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/contacts/cleanup", "{}").Code)
	f.cleanup = map[string][]string{"reg-a": {"C1", "C2"}}
	rec = do(t, h, "POST", "/contacts/cleanup", `{"registrar":"reg-a"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"deleted":{"reg-a":["C1","C2"]}}`, rec.Body.String())
	assert.Equal(t, []string{"CleanupContacts:", "CleanupContacts:", "CleanupContacts:reg-a"}, f.calls)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/contacts/cleanup", `{"bogus":1}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/contacts/cleanup", `{`).Code)
}

func TestDomainActionErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{&store.Error{Kind: store.KindPolicy, Value: "a.example", Reason: "already locked"}, http.StatusConflict},
		{eppsim.ErrNeedRegistrar, http.StatusBadRequest},
		{&store.Error{Kind: store.KindNotFound, Value: "a.example", Reason: "no such domain"}, http.StatusNotFound},
	} {
		rec := do(t, New(&fakeController{err: c.err}, Options{}), "POST", "/domain/lock", `{"domain":"a.example"}`)
		assert.Equal(t, c.want, rec.Code)
	}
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

func TestResetRegistrar(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/reset?registrar=reg-a", "")
	assert.Equal(t, 204, rec.Code)
	assert.Empty(t, rec.Body.String())
	assert.Equal(t, []string{"ResetRegistrar:reg-a"}, f.calls)

	f.calls = nil
	rec = do(t, h, "POST", "/reset?registrar=reg-a", `{"domains":[]}`)
	assert.Equal(t, 400, rec.Code)
	assert.Contains(t, rec.Body.String(), "a seed body cannot be combined with registrar: there is one shared baseline")
	assert.Empty(t, f.calls)

	for err, code := range map[error]int{
		eppsim.ErrRegistrarScopeRequired: 409, eppsim.ErrStateless: 409, eppsim.ErrNeedRegistrar: 400,
	} {
		f.err = err
		rec = do(t, h, "POST", "/reset?registrar=reg-a", "")
		assert.Equal(t, code, rec.Code, err.Error())
	}
	f.err = eppsim.ErrRegistrarScopeRequired
	rec = do(t, h, "POST", "/reset?registrar=reg-a", "")
	assert.Contains(t, rec.Body.String(), "per-registrar reset needs --state-scope registrar")

	f.err, f.calls = nil, nil
	rec = do(t, h, "POST", "/reset", "")
	assert.Equal(t, 200, rec.Code)
	assert.Equal(t, []string{"Reset"}, f.calls)
}

func TestSettleSessions(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{Token: "t"})
	assert.Equal(t, 401, do(t, h, "POST", "/settle", "").Code)
	assert.Equal(t, 401, do(t, h, "GET", "/sessions", "").Code)
	rec := do(t, h, "POST", "/settle", `{"ignored":1}`, "Authorization", "Bearer t")
	assert.Equal(t, 200, rec.Code)
	assert.JSONEq(t, `{"now":"2027-01-01T00:00:00Z"}`, rec.Body.String())
	f.err = eppsim.ErrStateless
	assert.Equal(t, 409, do(t, h, "POST", "/settle", "", "Authorization", "Bearer t").Code)
	f.err = nil
	rec = do(t, h, "GET", "/sessions", "", "Authorization", "Bearer t")
	assert.Equal(t, 200, rec.Code)
	var si eppsim.SessionInfo
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &si))
}

func TestSetPassword(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{Token: "t"})
	a := []string{"Authorization", "Bearer t"}
	assert.Equal(t, 401, do(t, h, "PUT", "/auth/reg-a", `{"password":"p1"}`).Code)
	rec := do(t, h, "PUT", "/auth/reg-a", `{"password":"p1"}`, a...)
	assert.Equal(t, 204, rec.Code)
	assert.Equal(t, []string{"SetPassword:reg-a:p1"}, f.calls)
	assert.Equal(t, 400, do(t, h, "PUT", "/auth/reg-a", `{"password":""}`, a...).Code)
	assert.Equal(t, 400, do(t, h, "PUT", "/auth/reg-a", `{"password":"x","extra":1}`, a...).Code)
	f.err = eppsim.ErrStrictAuthOff
	rec = do(t, h, "PUT", "/auth/reg-a", `{"password":"p1"}`, a...)
	assert.Equal(t, 409, rec.Code)
	assert.JSONEq(t, `{"error":"strict auth is off"}`, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "p1")
}

func TestMetricsInjectedHandler(t *testing.T) {
	called := 0
	inj := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.Header().Set("X-Injected", "1")
		_, _ = w.Write([]byte("injected 1\n"))
	})
	h := New(&fakeController{}, Options{Token: "t", MetricsHandler: inj})

	req := httptest.NewRequest("GET", "/metrics", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, 0, called)

	req = httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer t")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "injected 1\n", rec.Body.String())
	assert.Equal(t, "1", rec.Header().Get("X-Injected"))
	assert.Equal(t, 1, called)
}

func TestMetricsFallbackWithoutHandler(t *testing.T) {
	h := New(&fakeController{}, Options{})
	rec := do(t, h, "GET", "/metrics", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "epp_mock_up 1\n", rec.Body.String())
	assert.Equal(t, metrics.ContentType, rec.Header().Get("Content-Type"))
}

func TestVerificationOpenReport(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	rec := do(t, h, "POST", "/domain/verification/open", `{"registrar":"r","domain":"a.example","deactivation":"10d","deletion":"2026-03-01T00:00:00Z"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"deactivation"`)
	assert.Contains(t, rec.Body.String(), `"domain": "a.example"`)
	require.Len(t, f.calls, 1)
	assert.Contains(t, f.calls[0], "240h0m0s/0001-01-01T00:00:00Z:0s/2026-03-01T00:00:00Z")

	for _, body := range []string{
		`{"registrar":"r","domain":"a.example","deactivation":"garbage","deletion":"2d"}`,
		`{"registrar":"r","domain":"a.example","deactivation":"1y","deletion":"2y"}`,
		`{"registrar":"r","domain":"a.example","deactivation":"-1d","deletion":"2d"}`,
		`{"registrar":"r","deactivation":"1d","deletion":"2d"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, do(t, h, "POST", "/domain/verification/open", body).Code, body)
	}

	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/domain/verification/report", `{"registrar":"r","domain":"a.example"}`).Code)
	assert.Equal(t, "ReportVerificationCase:r:a.example", f.calls[len(f.calls)-1])
}
