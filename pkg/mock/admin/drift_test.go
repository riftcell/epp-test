//go:build unit

package admin

import (
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	adminpkg "github.com/riftcell/epp-test/internal/eppsim/admin"
)

// routeMethods maps every server admin route to its client method.
// ResetWithSeed and ResetRegistrar share POST /reset; ClearStatus shares POST /status; EnqueueMessage shares POST /poll/enqueue.
var routeMethods = map[string]string{
	"GET /healthz":                     "Healthz",
	"POST /reset":                      "Reset",
	"POST /clock/advance":              "AdvanceBy",
	"POST /clock/set":                  "SetClock",
	"GET /state":                       "State",
	"GET /metrics":                     "Metrics",
	"GET /info":                        "Info",
	"POST /poll/enqueue":               "Enqueue",
	"POST /status":                     "SetStatus",
	"POST /domain/lock":                "LockDomain",
	"POST /domain/unlock":              "UnlockDomain",
	"POST /domain/suspend":             "SuspendDomain",
	"POST /domain/reinstate":           "ReinstateDomain",
	"POST /contacts/cleanup":           "CleanupContacts",
	"POST /domain/verification/open":   "OpenVerificationCase",
	"POST /domain/verification/report": "ReportVerificationCase",
	"POST /pending/approve":            "ApprovePending",
	"POST /pending/deny":               "DenyPending",
	"GET /faults":                      "Faults",
	"PUT /faults":                      "SetFaults",
	"DELETE /faults":                   "ClearFaults",
	"GET /ca.pem":                      "CA",
	"POST /settle":                     "Settle",
	"GET /sessions":                    "Sessions",
	"PUT /auth/{clID}":                 "SetPassword",
}

func checkRoutes(routes []string, methods map[string]string, c reflect.Type) []string {
	var problems []string
	have := map[string]bool{}
	for _, r := range routes {
		have[r] = true
		name, ok := methods[r]
		if !ok {
			problems = append(problems, fmt.Sprintf("route %q has no client method: add a method to pkg/mock/admin and an entry to routeMethods", r))
			continue
		}
		if _, ok := c.MethodByName(name); !ok {
			problems = append(problems, fmt.Sprintf("route %q maps to missing client method %s", r, name))
		}
	}
	for r := range methods {
		if !have[r] {
			problems = append(problems, fmt.Sprintf("routeMethods entry %q has no server route", r))
		}
	}
	sort.Strings(problems)
	return problems
}

func TestRouteDrift(t *testing.T) {
	require.Empty(t, checkRoutes(adminpkg.Routes(), routeMethods, reflect.TypeOf(&Client{})))
}

func TestCheckRoutesDetectsDrift(t *testing.T) {
	ct := reflect.TypeOf(&Client{})
	routes := append(append([]string{}, adminpkg.Routes()...), "POST /fake")
	p := checkRoutes(routes, routeMethods, ct)
	require.Len(t, p, 1)
	require.Contains(t, p[0], "POST /fake")

	bad := map[string]string{"GET /healthz": "Nope"}
	require.NotEmpty(t, checkRoutes([]string{"GET /healthz"}, bad, ct))
	require.NotEmpty(t, checkRoutes(nil, bad, ct))
}

func TestNewMethodsExist(t *testing.T) {
	ct := reflect.TypeOf(&Client{})
	for _, n := range []string{"EnqueueMessage", "ResetRegistrar", "Settle", "Sessions", "SetPassword"} {
		_, ok := ct.MethodByName(n)
		require.True(t, ok, n)
	}
}
