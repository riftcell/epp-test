//go:build unit

package admin_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/pkg/fault"
)

type matrixMode struct {
	name string
	cfg  eppsim.Config
}

var matrixModes = []matrixMode{
	{"stateful-global", eppsim.Config{}},
	{"stateful-registrar", eppsim.Config{StateScope: eppsim.ScopeRegistrar}},
	{"stateful-connection", eppsim.Config{StateScope: eppsim.ScopeConnection}},
	{"stateless", eppsim.Config{Mode: eppsim.ModeStateless}},
	{"strict-auth", eppsim.Config{Auth: eppsim.AuthConfig{Strict: true, Users: map[string]string{"reg-a": "pw-a"}}}},
	{"fault-profile", eppsim.Config{Profile: fault.FaultProfile{ResponseDelay: "1ms"}}},
}

type matrixReq struct {
	name, method, path, body string
}

var matrixReqs = []matrixReq{
	{"healthz", "GET", "/healthz", ""},
	{"info", "GET", "/info", ""},
	{"metrics", "GET", "/metrics", ""},
	{"sessions", "GET", "/sessions", ""},
	{"faults", "GET", "/faults", ""},
	{"faults-put", "PUT", "/faults", `{"response_delay":"1ms"}`},
	{"faults-delete", "DELETE", "/faults", ""},
	{"ca.pem", "GET", "/ca.pem", ""},
	{"reset", "POST", "/reset", ""},
	{"reset-registrar", "POST", "/reset?registrar=reg-a", ""},
	{"state", "GET", "/state?registrar=reg-a", ""},
	{"settle", "POST", "/settle", ""},
	{"enqueue", "POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"hello"}`},
	{"status", "POST", "/status", `{"registrar":"reg-a","domain":"a.example","status":"serverHold","op":"set"}`},
	{"domain-lock", "POST", "/domain/lock", `{"registrar":"reg-a","domain":"a.example"}`},
	{"domain-unlock", "POST", "/domain/unlock", `{"registrar":"reg-a","domain":"a.example"}`},
	{"domain-suspend", "POST", "/domain/suspend", `{"registrar":"reg-a","domain":"a.example"}`},
	{"domain-reinstate", "POST", "/domain/reinstate", `{"registrar":"reg-a","domain":"a.example"}`},
	{"verification-open", "POST", "/domain/verification/open", `{"registrar":"reg-a","domain":"nope.example","deactivation":"1d","deletion":"2d"}`},
	{"verification-report", "POST", "/domain/verification/report", `{"registrar":"reg-a","domain":"a.example"}`},
	{"pending-approve", "POST", "/pending/approve", `{"registrar":"reg-a","domain":"a.example"}`},
	{"pending-deny", "POST", "/pending/deny", `{"registrar":"reg-a","domain":"a.example"}`},
	{"contacts-cleanup", "POST", "/contacts/cleanup", `{"registrar":"reg-a"}`},
	{"clock/advance", "POST", "/clock/advance", `{"duration":"1h"}`},
	{"clock/set", "POST", "/clock/set", `{"time":"2027-01-01T00:00:00Z"}`},
	{"auth", "PUT", "/auth/reg-a", `{"password":"pw-new"}`},
}

// matrixWant pins the status of every route in every configuration. A missing mode entry means 200.
var matrixWant = map[string]map[string]int{
	"healthz":             {},
	"info":                {},
	"metrics":             {},
	"sessions":            {},
	"faults":              {},
	"faults-put":          {},
	"faults-delete":       {},
	"ca.pem":              {"*": 404},
	"reset":               {"stateless": 409},
	"reset-registrar":     {"*": 409, "stateful-registrar": 204},
	"state":               {"stateless": 409},
	"settle":              {"stateless": 409},
	"enqueue":             {"stateless": 409, "stateful-connection": 409},
	"status":              {"stateless": 409, "stateful-connection": 409},
	"domain-lock":         {"stateless": 409, "stateful-connection": 409},
	"domain-unlock":       {"*": 409}, // not locked in a fresh registry: policy refusal
	"domain-suspend":      {"stateless": 409, "stateful-connection": 409},
	"domain-reinstate":    {"*": 409},                                               // not suspended in a fresh registry: policy refusal
	"verification-open":   {"stateless": 409, "stateful-connection": 409, "*": 404}, // unknown domain in a fresh registry
	"verification-report": {"stateless": 409, "stateful-connection": 409, "*": 404},
	"pending-approve":     {"stateless": 409, "stateful-connection": 409, "*": 404}, // nothing pending in a fresh registry
	"pending-deny":        {"stateless": 409, "stateful-connection": 409, "*": 404},
	"contacts-cleanup":    {"stateless": 409, "stateful-connection": 409},
	"clock/advance":       {"stateless": 409},
	"clock/set":           {"stateless": 409},
	"auth":                {"*": 409, "strict-auth": 204},
}

func wantStatus(req matrixReq, mode string) (int, bool) {
	m := matrixWant[req.name]
	if v, ok := m[mode]; ok {
		return v, true
	}
	if v, ok := m["*"]; ok {
		return v, true
	}
	return 200, false
}

type logSink struct {
	mu    sync.Mutex
	lines []string
}

func (l *logSink) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logSink) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func matrixDo(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer t")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	b, err := io.ReadAll(rec.Body)
	require.NoError(t, err)
	return rec.Code, string(b)
}

func TestRouteModeMatrix(t *testing.T) {
	for _, m := range matrixModes {
		t.Run(m.name, func(t *testing.T) {
			for _, rq := range matrixReqs {
				t.Run(rq.name, func(t *testing.T) {
					srv := newSim(t, m.cfg)
					h := admin.New(srv, admin.Options{Token: "t"})
					want, _ := wantStatus(rq, m.name)
					code, body := matrixDo(t, h, rq.method, rq.path, rq.body)
					require.Equal(t, want, code, body)
					if want == 409 {
						var e struct {
							Error string `json:"error"`
						}
						require.NoError(t, json.Unmarshal([]byte(body), &e), body)
						assert.NotEmpty(t, e.Error)
						if rq.name == "reset-registrar" && m.name != "stateless" {
							assert.Contains(t, e.Error, "--state-scope registrar")
						}
					}
				})
			}
		})
	}
}

func TestMatrixCoversEveryRoute(t *testing.T) {
	have := map[string]bool{}
	for _, rq := range matrixReqs {
		have[rq.method+" "+strings.SplitN(rq.path, "?", 2)[0]] = true
	}
	for _, r := range admin.Routes() {
		key := strings.ReplaceAll(r, "{clID}", "reg-a")
		assert.True(t, have[key], "route %s not in matrix", r)
	}
}

func TestPasswordNeverLeaks(t *testing.T) {
	sink := &logSink{}
	srv := newSim(t, eppsim.Config{
		Logf: sink.logf,
		Auth: eppsim.AuthConfig{Strict: true, Users: map[string]string{"reg-a": "pw-a"}},
	})
	h := admin.New(srv, admin.Options{Token: "t", Logf: sink.logf})
	code, body := matrixDo(t, h, "PUT", "/auth/reg-a", `{"password":"p2"}`)
	require.Equal(t, 204, code, body)
	code, _ = matrixDo(t, h, "PUT", "/auth/reg-a", `{"password":"p2","bogus":1}`)
	require.Equal(t, 400, code)
	for _, p := range []string{"/info", "/state?registrar=reg-a", "/sessions", "/metrics"} {
		code, body = matrixDo(t, h, "GET", p, "")
		require.Equal(t, 200, code, p)
		assert.NotContains(t, body, "p2", p)
		assert.NotContains(t, body, "pw-a", p)
	}
	assert.NotContains(t, sink.text(), "p2")
	assert.NotContains(t, sink.text(), "pw-a")
}
