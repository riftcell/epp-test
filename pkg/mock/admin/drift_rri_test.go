//go:build unit

package admin

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/rrisim/rriadmin"
)

// rriRouteMethods maps every RRI admin route to its client method.
var rriRouteMethods = map[string]string{
	"GET /healthz":        "Healthz",
	"POST /reset":         "Reset",
	"GET /state":          "State",
	"POST /clock/advance": "AdvanceBy",
	"POST /clock/set":     "SetClock",
	"POST /settle":        "Settle",
	"PUT /policy":         "SetPolicy",
	"GET /metrics":        "Metrics",

	"GET /domains/{name}/authinfo2": "RRIAuthInfo2",
}

func TestRRIRouteDrift(t *testing.T) {
	require.Empty(t, checkRoutes(rriadmin.Routes(), rriRouteMethods, reflect.TypeOf(&Client{})))
}

func TestCheckRRIRoutesDetectsDrift(t *testing.T) {
	ct := reflect.TypeOf(&Client{})
	routes := append(append([]string{}, rriadmin.Routes()...), "POST /fake")
	p := checkRoutes(routes, rriRouteMethods, ct)
	require.Len(t, p, 1)
	require.Contains(t, p[0], "POST /fake")
	require.NotEmpty(t, checkRoutes(nil, rriRouteMethods, ct))
}
