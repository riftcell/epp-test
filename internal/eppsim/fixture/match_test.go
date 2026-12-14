//go:build unit

package fixture

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustSet(t *testing.T, y string) *Set {
	t.Helper()
	s, _, err := Parse("t", []byte("version: 1\nfixtures:\n"+y))
	require.NoError(t, err)
	return s
}

func sel(t *testing.T, s *Set, cs *Counters, key string, req Request) (string, int, bool) {
	t.Helper()
	got, ok := s.Select(req, cs, key)
	if !ok {
		return "", 0, false
	}
	return got.Name(), got.Step(), true
}

func TestSelectMatchKeys(t *testing.T) {
	s := mustSet(t, `
  - {name: cmd, match: {command: "domain:create"}, respond: {code: 1000}}
  - {name: glob, match: {command: "domain:*"}, respond: {code: 1000}}
  - {name: obj, match: {object: contact}, respond: {code: 1000}}
  - {name: id, match: {id: "*.premium.example"}, respond: {code: 1000}}
  - {name: login, match: {login: reg-b}, respond: {code: 1000}}
  - {name: ext, match: {extensions: [urn:a, urn:b]}, respond: {code: 1000}}
`)
	cases := []struct {
		req  Request
		want string
		ok   bool
	}{
		{Request{Command: "domain:create"}, "cmd", true},
		{Request{Command: "domain:info"}, "glob", true},
		{Request{Command: "contact:info", Object: "contact"}, "obj", true},
		{Request{Command: "poll"}, "", false},
		{Request{Command: "x", IDs: []string{"x.premium.example"}}, "id", true},
		{Request{Command: "x", IDs: []string{"a.example", "b.premium.example"}}, "id", true},
		{Request{Command: "x"}, "", false},
		{Request{Command: "x", Login: "reg-b"}, "login", true},
		{Request{Command: "x", Login: "reg-a"}, "", false},
		{Request{Command: "x", ExtNS: []string{"urn:b", "urn:x", "urn:a"}}, "ext", true},
		{Request{Command: "x", ExtNS: []string{"urn:a"}}, "", false},
	}
	for _, c := range cases {
		name, _, ok := sel(t, s, NewCounters(), "", c.req)
		assert.Equal(t, c.ok, ok, "%+v", c.req)
		assert.Equal(t, c.want, name, "%+v", c.req)
	}
}

func TestSelectNoKeysMatchesAll(t *testing.T) {
	s := mustSet(t, "  - {name: all, respond: {code: 1000}}\n")
	_, _, ok := sel(t, s, NewCounters(), "", Request{Command: "poll"})
	assert.True(t, ok)
}

func TestSelectFirstMatchWins(t *testing.T) {
	s := mustSet(t, `
  - {name: F1, match: {command: "domain:info"}, respond: {code: 1000}}
  - {name: F2, match: {command: "domain:*"}, respond: {code: 1000}}
`)
	name, _, _ := sel(t, s, NewCounters(), "", Request{Command: "domain:info"})
	assert.Equal(t, "F1", name)
}

func TestSelectSequenceFallsThrough(t *testing.T) {
	s := mustSet(t, `
  - name: seq
    match: {command: "domain:info"}
    responses: [{code: 2400}, {code: 2302}]
  - {name: later, match: {command: "domain:*"}, respond: {code: 1000}}
`)
	cs := NewCounters()
	r := Request{Command: "domain:info"}
	n, st, ok := sel(t, s, cs, "", r)
	assert.True(t, ok)
	assert.Equal(t, "seq", n)
	assert.Equal(t, 0, st)
	n, st, _ = sel(t, s, cs, "", r)
	assert.Equal(t, "seq", n)
	assert.Equal(t, 1, st)
	n, st, _ = sel(t, s, cs, "", r)
	assert.Equal(t, "later", n)
	assert.Equal(t, 0, st)
}

func TestSelectRespondRepeats(t *testing.T) {
	s := mustSet(t, "  - {name: r, respond: {code: 1000}}\n")
	cs := NewCounters()
	for range 5 {
		n, st, ok := sel(t, s, cs, "", Request{Command: "poll"})
		assert.True(t, ok)
		assert.Equal(t, "r", n)
		assert.Equal(t, 0, st)
	}
}

func TestSelectOccurrence(t *testing.T) {
	s := mustSet(t, "  - {name: o, match: {occurrence: 2}, respond: {code: 1000}}\n")
	cs := NewCounters()
	r := Request{Command: "poll"}
	_, _, ok := sel(t, s, cs, "", r)
	assert.False(t, ok)
	_, st, ok := sel(t, s, cs, "", r)
	assert.True(t, ok)
	assert.Equal(t, 0, st)
	_, _, ok = sel(t, s, cs, "", r)
	assert.False(t, ok)
}

func TestSelectCountingIndependentOfWinner(t *testing.T) {
	s := mustSet(t, `
  - {name: F1, match: {id: a.example}, respond: {code: 1000}}
  - {name: F2, match: {command: "domain:info", occurrence: 2}, respond: {code: 1000}}
`)
	cs := NewCounters()
	n, _, _ := sel(t, s, cs, "", Request{Command: "domain:info", IDs: []string{"a.example"}})
	assert.Equal(t, "F1", n)
	n, _, ok := sel(t, s, cs, "", Request{Command: "domain:info", IDs: []string{"b.example"}})
	assert.True(t, ok)
	assert.Equal(t, "F2", n)
}

func TestCountersScopeAndReset(t *testing.T) {
	s := mustSet(t, "  - {name: s, responses: [{code: 2400}, {code: 2302}]}\n")
	cs := NewCounters()
	r := Request{Command: "poll"}
	for want := range 2 {
		_, st, ok := sel(t, s, cs, "reg-a", r)
		assert.True(t, ok)
		assert.Equal(t, want, st)
	}
	_, _, ok := sel(t, s, cs, "reg-a", r)
	assert.False(t, ok)
	_, st, ok := sel(t, s, cs, "reg-b", r)
	assert.True(t, ok)
	assert.Equal(t, 0, st)
	// separate Counters never share counts
	_, st, ok = sel(t, s, NewCounters(), "reg-a", r)
	assert.True(t, ok)
	assert.Equal(t, 0, st)
	cs.Reset()
	_, st, ok = sel(t, s, cs, "reg-a", r)
	assert.True(t, ok)
	assert.Equal(t, 0, st)
}

func TestCountersConcurrent(t *testing.T) {
	s := mustSet(t, "  - {name: s, responses: [{code: 2400}, {code: 2400}, {code: 2400}]}\n")
	cs := NewCounters()
	var total atomic.Int64
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if _, ok := s.Select(Request{Command: "poll"}, cs, ""); ok {
					total.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int64(3), total.Load())
}

func TestRequestField(t *testing.T) {
	r := Request{Command: "c", Object: "o", IDs: []string{"i1", "i2"}, Login: "l", ClTRID: "t", TransferOp: "x", PollOp: "p", MsgID: "m"}
	want := map[string]string{"id": "i1", "name": "i1", "clID": "l", "clTRID": "t", "command": "c", "object": "o", "transferOp": "x", "pollOp": "p", "msgID": "m"}
	for k, v := range want {
		got, ok := r.Field(k)
		assert.True(t, ok, k)
		assert.Equal(t, v, got, k)
	}
	got, ok := Request{}.Field("id")
	assert.True(t, ok)
	assert.Empty(t, got)
	_, ok = r.Field("bogus")
	assert.False(t, ok)
	for _, n := range RequestFields() {
		_, ok := r.Field(n)
		assert.True(t, ok, n)
	}
}
