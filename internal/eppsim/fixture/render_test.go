//go:build unit

package fixture

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pick(t *testing.T, y string, req Request) Selection {
	t.Helper()
	s := mustSet(t, y)
	got, ok := s.Select(req, NewCounters(), "")
	require.True(t, ok)
	return got
}

func TestRenderShorthandEscapes(t *testing.T) {
	sl := pick(t, "  - {name: f, respond: {code: 2400, msg: \"retry {{clTRID}}\", delay: 20ms}}\n", Request{Command: "poll"})
	r, err := sl.Render(Env{ClTRID: `a<b&"c`})
	require.NoError(t, err)
	assert.Nil(t, r.Raw)
	assert.EqualValues(t, 2400, r.Code)
	assert.Equal(t, `retry a&lt;b&amp;&#34;c`, r.Msg)
	assert.Equal(t, 20*time.Millisecond, r.Delay)
}

func TestRenderReqAndNow(t *testing.T) {
	sl := pick(t, "  - name: f\n    respond:\n      code: 1000\n      resData: '<domain:name>{{req \"id\"}}</domain:name>'\n      extension: '<x:t xmlns:x=\"urn:x\">{{now}}</x:t>'\n", Request{Command: "x", IDs: []string{"x&y.example"}})
	loc := time.FixedZone("p2", 2*3600)
	r, err := sl.Render(Env{Req: Request{IDs: []string{"x&y.example"}}, Now: time.Date(2026, 1, 15, 10, 0, 0, 0, loc)})
	require.NoError(t, err)
	assert.Equal(t, `<domain:name>x&amp;y.example</domain:name>`, r.ResData)
	assert.Equal(t, `<x:t xmlns:x="urn:x">2026-01-15T08:00:00Z</x:t>`, r.Ext)
}

func TestRenderSvTRIDMemoised(t *testing.T) {
	sl := pick(t, "  - name: f\n    respond:\n      code: 1000\n      msg: 'a {{svTRID}}'\n      resData: '<a>{{svTRID}}{{svTRID}}</a>'\n", Request{Command: "x"})
	var calls atomic.Int32
	r, err := sl.Render(Env{SvTRID: func() string { calls.Add(1); return "SV-1" }})
	require.NoError(t, err)
	assert.EqualValues(t, 1, calls.Load())
	assert.Equal(t, "a SV-1", r.Msg)
	assert.Equal(t, "<a>SV-1SV-1</a>", r.ResData)

	sl = pick(t, "  - {name: f, respond: {code: 1000, msg: plain}}\n", Request{Command: "x"})
	calls.Store(0)
	_, err = sl.Render(Env{SvTRID: func() string { calls.Add(1); return "x" }})
	require.NoError(t, err)
	assert.EqualValues(t, 0, calls.Load())
}

func TestRenderSvTRIDNil(t *testing.T) {
	sl := pick(t, "  - {name: f, respond: {code: 1000, msg: '{{svTRID}}'}}\n", Request{Command: "x"})
	_, err := sl.Render(Env{})
	assert.Error(t, err)
}

func TestRenderRaw(t *testing.T) {
	body := `<?xml version="1.0"?>` + "\n" + `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>ok</msg></result><trID><clTRID>{{clTRID}}</clTRID><svTRID>{{svTRID}}</svTRID></trID></response></epp>`
	s, _, err := Parse("t", []byte(rawFixture(body)))
	require.NoError(t, err)
	sl, ok := s.Select(Request{Command: "x"}, NewCounters(), "")
	require.True(t, ok)
	r, err := sl.Render(Env{ClTRID: "c&1", SvTRID: func() string { return "S1" }})
	require.NoError(t, err)
	assert.NotNil(t, r.Raw)
	assert.Contains(t, string(r.Raw), "<clTRID>c&amp;1</clTRID><svTRID>S1</svTRID>")
	assert.Contains(t, string(r.Raw), `<result code="1000"><msg>ok</msg></result>`)
}

func TestRenderConcurrent(t *testing.T) {
	sl := pick(t, "  - {name: f, respond: {code: 1000, msg: '{{clTRID}} {{svTRID}}'}}\n", Request{Command: "x"})
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := sl.Render(Env{ClTRID: "c", SvTRID: func() string { return "s" }})
			assert.NoError(t, err)
			assert.Equal(t, "c s", r.Msg)
		}()
	}
	wg.Wait()
}
