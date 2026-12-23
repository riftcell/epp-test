//go:build unit

package rrisim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

func mkReq(regAcc string, kv ...string) Request {
	q := Request{RegAcc: regAcc, Fields: map[string][]string{}}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Fields[kv[i]] = append(q.Fields[kv[i]], kv[i+1])
	}
	return q
}

func newReg(t *testing.T, p Policy) *Registry {
	t.Helper()
	return New(Config{Clock: simtime.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), Policy: p})
}

func firstCode(r Response) string {
	if len(r.Messages) == 0 {
		return ""
	}
	return r.Messages[0].Code.ID
}

func TestRegistryNew(t *testing.T) {
	assert.Panics(t, func() { New(Config{}) })
	r := newReg(t, Policy{})
	assert.Equal(t, DefaultRedemption, r.Config().Redemption)
	assert.Equal(t, "1", r.NextSTID())
	assert.Equal(t, "2", r.NextSTID())
	assert.True(t, strings.HasPrefix(r.Now().Format(time.RFC3339), "2027"))
}
