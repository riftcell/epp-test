//go:build unit

package adminhttp

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) Now() time.Time { return f.t }
func (f *fakeClock) AdvanceBy(spec string) (time.Time, error) {
	d, err := time.ParseDuration(spec)
	if err != nil {
		return f.t, err
	}
	f.t = f.t.Add(d)
	return f.t, nil
}
func (f *fakeClock) SetClock(t time.Time) (time.Time, error) { f.t = t; return t, nil }

func do(h http.Handler, method, url, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuth(t *testing.T) {
	h := NewHelper(Options{Token: "s3cret"})
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	mux := Mux(h, []Route{{"GET /healthz", true, h.Healthz}, {"GET /x", false, ok}})

	assert.Equal(t, http.StatusOK, do(mux, "GET", "/healthz", "", "").Code)
	w := do(mux, "GET", "/x", "", "")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
	assert.JSONEq(t, `{"error":"unauthorized"}`, w.Body.String())
	assert.Equal(t, http.StatusUnauthorized, do(mux, "GET", "/x", "", "wrong").Code)
	assert.Equal(t, http.StatusNoContent, do(mux, "GET", "/x", "", "s3cret").Code)

	open := Mux(NewHelper(Options{}), []Route{{"GET /x", false, ok}})
	assert.Equal(t, http.StatusNoContent, do(open, "GET", "/x", "", "").Code)
	assert.Equal(t, []string{"GET /healthz", "GET /x"}, Patterns([]Route{{Pattern: "GET /healthz"}, {Pattern: "GET /x"}}))
}

func TestValidateBind(t *testing.T) {
	require.NoError(t, ValidateBind("127.0.0.1:0", "", "X_TOKEN"))
	require.NoError(t, ValidateBind("localhost:1", "", "X_TOKEN"))
	require.NoError(t, ValidateBind("[::1]:1", "", "X_TOKEN"))
	require.NoError(t, ValidateBind("0.0.0.0:1", "tok", "X_TOKEN"))
	err := ValidateBind("0.0.0.0:1", "", "X_TOKEN")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "set --admin-token or X_TOKEN")
	require.Error(t, ValidateBind(":1", "", "X_TOKEN"))
}

func TestClockHandlers(t *testing.T) {
	h := NewHelper(Options{})
	c := &fakeClock{t: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	onErr := func(w http.ResponseWriter, err error) { h.WriteJSON(w, http.StatusBadRequest, Msg(err)) }

	w := do(h.Advance(c, onErr), "POST", "/clock/advance", `{"duration":"36h"}`, "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"now":"2027-01-02T12:00:00Z"}`, w.Body.String())
	w = do(h.Advance(c, onErr), "POST", "/clock/advance?by=1h", "", "")
	assert.JSONEq(t, `{"now":"2027-01-02T13:00:00Z"}`, w.Body.String())
	assert.Equal(t, http.StatusBadRequest, do(h.Advance(c, onErr), "POST", "/clock/advance", "", "").Code)

	w = do(h.SetClock(c, onErr), "POST", "/clock/set", `{"time":"2030-05-05T00:00:00Z"}`, "")
	assert.JSONEq(t, `{"now":"2030-05-05T00:00:00Z"}`, w.Body.String())
	assert.Equal(t, http.StatusBadRequest, do(h.SetClock(c, onErr), "POST", "/clock/set", `{"time":"nope"}`, "").Code)
	assert.Equal(t, http.StatusBadRequest, do(h.SetClock(c, onErr), "POST", "/clock/set", `{"x":1}`, "").Code)
}

func TestLeaf(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "./internal/adminhttp")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	require.NoError(t, err)
	const mod = "github.com/riftcell/epp-test/"
	for _, dep := range strings.Fields(string(out)) {
		bad := dep == mod+"internal/eppsim" ||
			strings.HasPrefix(dep, mod+"pkg/epp/") ||
			strings.HasPrefix(dep, mod+"internal/eppsim/store") ||
			strings.HasPrefix(dep, mod+"internal/eppsim/seed")
		assert.False(t, bad, "adminhttp must stay a leaf, found dep %s", dep)
	}
}
