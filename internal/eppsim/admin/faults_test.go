//go:build unit

package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFaultsPutGetYAMLAndJSON(t *testing.T) {
	h := New(&fakeController{}, Options{})
	rec := do(t, h, "PUT", "/faults", "response_delay: 50ms-500ms\n")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"response_delay": "50ms-500ms"`)

	rec = do(t, h, "GET", "/faults", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"response_delay": "50ms-500ms"`)

	rec = do(t, h, "GET", "/faults", "", "Accept", "application/yaml")
	assert.Equal(t, "application/yaml", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Body.String(), "response_delay: 50ms-500ms")

	rec = do(t, h, "PUT", "/faults", `{"login_delay":"1s"}`, "Content-Type", "application/json")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"login_delay": "1s"`)

	rec = do(t, h, "PUT", "/faults", "x", "Content-Type", "text/plain")
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
}

func TestFaultsInvalid(t *testing.T) {
	h := New(&fakeController{}, Options{})
	for body, key := range map[string]string{
		"bogus: 1\n":                       "bogus",
		"response_delay: nope\n":           "response_delay",
		"logins: [a]\nconnect_delay: 1s\n": "connect_delay",
	} {
		rec := do(t, h, "PUT", "/faults", body)
		assert.Equal(t, http.StatusBadRequest, rec.Code, body)
		assert.Contains(t, rec.Body.String(), key, body)
	}
}

func TestFaultsReplaceDeleteReset(t *testing.T) {
	f := &fakeController{}
	h := New(f, Options{})
	do(t, h, "PUT", "/faults", "response_delay: 1s\n")
	rec := do(t, h, "PUT", "/faults", "login_delay: 2s\n")
	assert.Contains(t, rec.Body.String(), "login_delay")
	assert.NotContains(t, rec.Body.String(), "response_delay")

	assert.Equal(t, http.StatusOK, do(t, h, "POST", "/reset", "").Code)
	assert.Contains(t, do(t, h, "GET", "/faults", "").Body.String(), "login_delay")

	rec = do(t, h, "DELETE", "/faults", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{}`, rec.Body.String())
	assert.JSONEq(t, `{}`, do(t, h, "GET", "/faults", "").Body.String())
}

func TestFaultsAuthAndLimit(t *testing.T) {
	h := New(&fakeController{}, Options{Token: "t0k", MaxBody: 16, CAPEM: []byte("PEM")})
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		assert.Equal(t, http.StatusUnauthorized, do(t, h, m, "/faults", "").Code, m)
	}
	assert.Equal(t, http.StatusUnauthorized, do(t, h, "GET", "/ca.pem", "").Code)
	rec := do(t, h, "PUT", "/faults", strings.Repeat("a", 64), "Authorization", "Bearer t0k")
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)

	rec = do(t, h, "GET", "/ca.pem", "", "Authorization", "Bearer t0k")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/x-pem-file", rec.Header().Get("Content-Type"))
	assert.Equal(t, "PEM", rec.Body.String())

	none := New(&fakeController{}, Options{})
	assert.Equal(t, http.StatusNotFound, do(t, none, "GET", "/ca.pem", "").Code)
}

func TestRoutes(t *testing.T) {
	assert.ElementsMatch(t, []string{
		"GET /healthz", "POST /reset", "POST /clock/advance", "POST /clock/set", "GET /state",
		"GET /metrics", "GET /info", "POST /poll/enqueue", "POST /status",
		"POST /domain/lock", "POST /domain/unlock", "POST /domain/suspend", "POST /domain/reinstate", "POST /domain/verification/open", "POST /domain/verification/report", "POST /pending/approve", "POST /pending/deny", "POST /contacts/cleanup",
		"GET /faults", "PUT /faults", "DELETE /faults", "GET /ca.pem", "POST /settle", "GET /sessions", "PUT /auth/{clID}",
	}, Routes())
}
