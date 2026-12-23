//go:build unit

package rrisim

import (
	"crypto/md5"
	"encoding/hex"
	"testing"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func kv(pairs ...string) map[string][]string {
	m := map[string][]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = append(m[pairs[i]], pairs[i+1])
	}
	return m
}

func newRegCfg(t *testing.T, users map[string]string) *Registry {
	t.Helper()
	return New(Config{Clock: simtime.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), Users: users})
}

func login(t *testing.T, r *Registry) *Session {
	s := &Session{}
	require.Equal(t, "success", r.Login(s, kv("action", "LOGIN", "user", acc, "password", "x")).Result)
	return s
}

func TestDispatchLoginOpen(t *testing.T) {
	r := newReg(t, Policy{})
	s := &Session{}
	resp := r.Login(s, kv("user", acc, "password", "anything"))
	assert.Equal(t, "success", resp.Result)
	assert.True(t, s.LoggedIn)
	assert.Equal(t, acc, s.RegAcc)
	s2 := &Session{}
	resp = r.Login(s2, kv("user", ""))
	assert.Equal(t, "failed", resp.Result)
	assert.Equal(t, CodeLoginFirst.ID, firstCode(resp))
}

func TestLoginStrict(t *testing.T) {
	sum := md5.Sum([]byte("pw"))
	r := newRegCfg(t, map[string]string{"DENIC-1": hex.EncodeToString(sum[:])})
	s := &Session{}
	assert.Equal(t, "success", r.Login(s, kv("user", "DENIC-1", "password", hex.EncodeToString(sum[:]))).Result)
	assert.True(t, s.LoggedIn)
	s = &Session{}
	resp := r.Login(s, kv("user", "DENIC-1", "password", "bad"))
	assert.Equal(t, "failed", resp.Result)
	assert.Equal(t, CodeLoginFirst.ID, firstCode(resp))
	assert.False(t, s.LoggedIn)
	assert.Equal(t, "failed", r.Login(&Session{}, kv("user", "nobody", "password", "x")).Result)
}

func TestDispatchPreLoginGuard(t *testing.T) {
	r := newReg(t, Policy{})
	resp := r.Handle(&Session{}, kv("action", "CREATE", "object", "contact", "handle", acc+"-P1"), HandleOptions{})
	assert.Equal(t, "failed", resp.Result)
	assert.Equal(t, CodeLoginFirst.ID, firstCode(resp))
	assert.Empty(t, r.contacts)
}

func TestDispatchFlowAndLogout(t *testing.T) {
	r := newReg(t, Policy{})
	s := &Session{}
	require.Equal(t, "success", r.Handle(s, kv("action", "LOGIN", "user", acc, "password", "x"), HandleOptions{}).Result)
	p := person(acc + "-P1")
	f := p.Fields
	f["action"] = []string{"CREATE"}
	f["object"] = []string{"contact"}
	f["ctid"] = []string{"abc"}
	resp := r.Handle(s, f, HandleOptions{})
	require.Equal(t, "success", resp.Result)
	assert.Equal(t, "abc", resp.CTID)
	require.Equal(t, "success", r.ContactCreate(mkReq(acc, "handle", acc+"-R1", "type", "REQUEST")).Result)
	d := create("example.de").Fields
	d["action"] = []string{"CREATE"}
	require.Equal(t, "success", r.Handle(s, d, HandleOptions{}).Result)
	info := r.Handle(s, kv("action", "info", "domain", "example.de"), HandleOptions{})
	assert.Equal(t, "success", info.Result)
	v, _ := field(info, "Domain")
	assert.Equal(t, "example.de", v)
	assert.Equal(t, "success", r.Handle(s, kv("action", "LOGOUT"), HandleOptions{}).Result)
	assert.False(t, s.LoggedIn)
}

func TestDispatchUnsupported(t *testing.T) {
	r := newReg(t, Policy{})
	s := login(t, r)
	for _, a := range []string{"UPDATE", "DELETE"} {
		resp := r.Handle(s, kv("action", a, "object", "contact", "handle", "h"), HandleOptions{})
		assert.Equal(t, CodeMockUnsupportedAction.ID, firstCode(resp), a)
	}
	assert.Equal(t, CodeActionBad.ID, firstCode(r.Handle(s, kv("action", "BOGUS"), HandleOptions{})))
	assert.Equal(t, CodeActionMissing.ID, firstCode(r.Handle(s, kv("domain", "x.de"), HandleOptions{})))
}

func TestClassifyCommand(t *testing.T) {
	assert.Equal(t, "domain:create", ClassifyCommand(kv("action", "create", "domain", "a.de")))
	assert.Equal(t, "contact:create", ClassifyCommand(kv("action", "CREATE", "object", "contact")))
	assert.Equal(t, "contact:info", ClassifyCommand(kv("action", "INFO", "handle", "h")))
	assert.Equal(t, "domain:check", ClassifyCommand(kv("action", "CHECK", "domain", "a.de")))
	assert.Equal(t, "domain:update", ClassifyCommand(kv("action", "UPDATE", "domain", "a.de")))
	assert.Equal(t, "domain:delete", ClassifyCommand(kv("action", "DELETE", "domain", "a.de")))
	for _, a := range []string{"CHHOLDER", "RESTORE", "LOGIN", "LOGOUT", "TRANSIT", ""} {
		assert.Equal(t, "", ClassifyCommand(kv("action", a)), a)
	}
}
