//go:build unit

package rri_test

import (
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

// startSimWith starts a stateful RRI simulator with the admin API and the fixed virtual clock; opts override the defaults.
func startSimWith(t *testing.T, opts ...rrimock.SimOption) *rrimock.SimServer {
	t.Helper()
	return rrimock.NewSimServer(t, append([]rrimock.SimOption{rrimock.WithAdmin(""), rrimock.WithClockStart(clockStart)}, opts...)...)
}

// send runs q on c and fails the test on a transport error.
func send(t *testing.T, c *gorri.Client, q *gorri.Query) *gorri.Response {
	t.Helper()
	r, err := c.SendQuery(q)
	require.NoError(t, err)
	require.NotNil(t, r)
	return r
}

// msgIDs lists the ids of all INFO, WARNING and ERROR messages of a response.
func msgIDs(r *gorri.Response) []int64 {
	var ids []int64
	for _, l := range [][]gorri.BusinessMessage{r.InfoMessages(), r.WarningMessages(), r.ErrorMessages()} {
		for _, m := range l {
			ids = append(ids, m.ID())
		}
	}
	return ids
}

func requireOK(t *testing.T, r *gorri.Response) {
	t.Helper()
	require.True(t, r.IsSuccessful(), "response: %s", r.String())
}

func requireFail(t *testing.T, r *gorri.Response, code int64) {
	t.Helper()
	require.False(t, r.IsSuccessful(), "response: %s", r.String())
	require.Contains(t, msgIDs(r), code, "response: %s", r.String())
}
