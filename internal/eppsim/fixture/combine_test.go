//go:build unit

package fixture

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const rawNS = `xmlns="urn:ietf:params:xml:ns:epp-1.0"`

func rawDoc(msg string) string {
	return `<epp ` + rawNS + `><response><result code="1000"><msg>` + msg + `</msg></result></response></epp>`
}

func TestNewRawSet(t *testing.T) {
	s, warns, err := NewRawSet("replay", []RawFixture{{Name: "r1", Command: "domain:info", ID: "a.example", Steps: []string{rawDoc("one"), rawDoc("two")}}})
	require.NoError(t, err)
	assert.Empty(t, warns)
	cs := NewCounters()
	for _, want := range []string{"one", "two"} {
		sel, ok := s.Select(Request{Command: "domain:info", IDs: []string{"a.example"}}, cs, "")
		require.True(t, ok)
		r, err := sel.Render(Env{})
		require.NoError(t, err)
		assert.Contains(t, string(r.Raw), want)
	}
	assert.False(t, s.HasEffect())

	_, _, err = NewRawSet("replay", nil)
	require.Error(t, err)
	_, _, err = NewRawSet("replay", []RawFixture{{Name: "x", Command: "domain:info", Steps: []string{"<epp"}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"x"`)
	_, _, err = NewRawSet("replay", []RawFixture{{Name: "x", Command: "login", Steps: []string{rawDoc("a")}}})
	require.Error(t, err)
	_, _, err = NewRawSet("replay", []RawFixture{
		{Name: "x", Command: "poll", Steps: []string{rawDoc("a")}},
		{Name: "x", Command: "poll", Steps: []string{rawDoc("a")}},
	})
	require.Error(t, err)
	_, warns, err = NewRawSet("replay", []RawFixture{{Name: "x", Command: "poll",
		Steps: []string{`<epp ` + rawNS + `><response><trID><clTRID>x</clTRID></trID></response></epp>`}}})
	require.NoError(t, err)
	assert.Len(t, warns, 1)
}

func TestCombine(t *testing.T) {
	a, _, err := NewRawSet("a", []RawFixture{{Name: "fa", Command: "poll", Steps: []string{rawDoc("A")}}})
	require.NoError(t, err)
	b, _, err := NewRawSet("b", []RawFixture{{Name: "fb", Command: "poll", Steps: []string{rawDoc("B")}}})
	require.NoError(t, err)

	got, err := Combine(nil, nil)
	require.NoError(t, err)
	assert.Nil(t, got)
	got, _ = Combine(a, nil)
	assert.Same(t, a, got)
	got, _ = Combine(nil, b)
	assert.Same(t, b, got)

	got, err = Combine(a, b)
	require.NoError(t, err)
	assert.Equal(t, 2, got.Len())
	assert.Equal(t, 1, a.Len())
	name, _, ok := sel(t, got, NewCounters(), "", Request{Command: "poll"})
	assert.True(t, ok)
	assert.Equal(t, "fa", name)

	_, err = Combine(a, a)
	require.Error(t, err)
}
