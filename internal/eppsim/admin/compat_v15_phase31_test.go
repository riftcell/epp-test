//go:build unit

package admin_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
)

// TestV15CompatEnqueueOldBody pins the answer of POST /poll/enqueue for the pre-Phase 31 body (registrar and msg
// only): the same four-key JSON, the same status codes for the refused bodies.
func TestV15CompatEnqueueOldBody(t *testing.T) {
	c := startAdmin(t, newSim(t, eppsim.Config{}), "")

	code, body := c.do("POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"hello"}`)
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, `{"registrar":"reg-a","id":"1","qDate":"2026-01-01T00:00:00Z","msg":"hello"}`, body)

	code, body = c.do("POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"second"}`)
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, `{"registrar":"reg-a","id":"2","qDate":"2026-01-01T00:00:00Z","msg":"second"}`, body)

	code, body = c.do("POST", "/poll/enqueue", `{"registrar":"reg-a","msg":"x","bogus":1}`)
	assert.Equal(t, http.StatusBadRequest, code, body)
	code, _ = c.do("POST", "/poll/enqueue", `{"msg":"hello"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = c.do("POST", "/poll/enqueue", `{"registrar":"reg-a"}`)
	assert.Equal(t, http.StatusBadRequest, code)
}
