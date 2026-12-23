//go:build unit

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/internal/eppsim/promreg"
)

func TestWiredMetricsHandlerTokenAndContentType(t *testing.T) {
	srv, err := eppsim.NewServer(eppsim.Config{})
	require.NoError(t, err)
	ts := httptest.NewServer(admin.New(srv, admin.Options{Token: "t", MetricsHandler: promreg.NewHandler(srv.Snapshot)}))
	t.Cleanup(ts.Close)

	resp, err := http.Get(ts.URL + "/metrics")
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/metrics", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer t")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.True(t, strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain; version=0.0.4"), resp.Header.Get("Content-Type"))
	require.Contains(t, string(body), "# TYPE epp_mock_build_info gauge")
	require.Contains(t, string(body), "epp_mock_connections_total")
}
