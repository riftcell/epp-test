//go:build unit

package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	d40 = "49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC"
	d64 = "49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD"
	d96 = d64 + "49FD46E6C4B45C55D4AC49FD46E6C4B4"
)

func dsErr(t *testing.T, err error) (Kind, string) {
	t.Helper()
	var se *Error
	require.ErrorAs(t, err, &se)
	return se.Kind, se.Value
}

func TestParseDS(t *testing.T) {
	ok, err := ParseDS(DSInput{"12345", "3", "1", d40})
	require.NoError(t, err)
	assert.Equal(t, DSRecord{12345, 3, 1, d40}, ok)

	low, err := ParseDS(DSInput{" 12345 ", "3", "1", strings.ToLower(d40)})
	require.NoError(t, err)
	assert.Equal(t, d40, low.Digest)

	cases := []struct {
		name string
		in   DSInput
		kind Kind
		val  string
	}{
		{"missing keyTag", DSInput{"", "3", "1", d40}, KindMissing, "secDNS:keyTag"},
		{"missing alg", DSInput{"1", "", "1", d40}, KindMissing, "secDNS:alg"},
		{"missing digestType", DSInput{"1", "3", "", d40}, KindMissing, "secDNS:digestType"},
		{"missing digest", DSInput{"1", "3", "1", ""}, KindMissing, "secDNS:digest"},
		{"keyTag high", DSInput{"65536", "3", "1", d40}, KindSyntax, "secDNS:keyTag"},
		{"keyTag neg", DSInput{"-1", "3", "1", d40}, KindSyntax, "secDNS:keyTag"},
		{"keyTag text", DSInput{"abc", "3", "1", d40}, KindSyntax, "secDNS:keyTag"},
		{"alg high", DSInput{"1", "256", "1", d40}, KindSyntax, "secDNS:alg"},
		{"digestType high", DSInput{"1", "3", "256", d40}, KindSyntax, "secDNS:digestType"},
		{"digest non-hex", DSInput{"1", "3", "1", "XYZ"}, KindSyntax, "secDNS:digest"},
		{"digest odd", DSInput{"1", "3", "3", "ABC"}, KindSyntax, "secDNS:digest"},
		{"sha1 needs 40", DSInput{"1", "3", "1", d64}, KindPolicy, "secDNS:digest"},
		{"sha256 needs 64", DSInput{"1", "3", "2", d40}, KindPolicy, "secDNS:digest"},
		{"sha384 needs 96", DSInput{"1", "3", "4", d64}, KindPolicy, "secDNS:digest"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseDS(c.in)
			require.Error(t, err)
			k, v := dsErr(t, err)
			assert.Equal(t, c.kind, k)
			assert.Equal(t, c.val, v)
		})
	}
	for _, in := range []DSInput{{"1", "3", "2", d64}, {"1", "3", "4", d96}, {"1", "3", "3", "ABCD"}, {"1", "3", "200", "AB"}} {
		_, err := ParseDS(in)
		assert.NoError(t, err, "%+v", in)
	}
}

func TestParseMaxSigLife(t *testing.T) {
	v, err := parseMaxSigLife("604800")
	require.NoError(t, err)
	assert.Equal(t, 604800, v)
	for _, s := range []string{"0", "-5", "2147483648", "x", ""} {
		_, err := parseMaxSigLife(s)
		require.Error(t, err, s)
		k, val := dsErr(t, err)
		assert.Equal(t, KindSyntax, k)
		assert.Equal(t, "secDNS:maxSigLife", val)
	}
}

func dsIn(tag string) DSInput { return DSInput{tag, "3", "1", d40} }
func dsRec(tag int) DSRecord  { return DSRecord{tag, 3, 1, d40} }

func TestApplyDSChange(t *testing.T) {
	a, b, c := dsRec(1), dsRec(2), dsRec(3)
	cur := []DSRecord{a, b}

	got, err := applyDSChange(cur, DSChange{Rem: []DSInput{dsIn("1")}}, 0)
	require.NoError(t, err)
	assert.Equal(t, []DSRecord{b}, got)

	got, err = applyDSChange(cur, DSChange{RemAll: true}, 0)
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = applyDSChange(cur, DSChange{RemAll: true, Add: []DSInput{dsIn("1")}}, 0)
	require.NoError(t, err)
	assert.Equal(t, []DSRecord{a}, got)

	got, err = applyDSChange(cur, DSChange{Rem: []DSInput{dsIn("1")}, Add: []DSInput{dsIn("1")}}, 0)
	require.NoError(t, err)
	assert.Equal(t, []DSRecord{b, a}, got)

	_, err = applyDSChange(cur, DSChange{Rem: []DSInput{dsIn("3")}}, 0)
	k, _ := dsErr(t, err)
	assert.Equal(t, KindNotFound, k)

	_, err = applyDSChange(cur, DSChange{Add: []DSInput{dsIn("1")}}, 0)
	k, _ = dsErr(t, err)
	assert.Equal(t, KindExists, k)

	_, err = applyDSChange(cur, DSChange{Add: []DSInput{dsIn("3"), dsIn("3")}}, 0)
	k, _ = dsErr(t, err)
	assert.Equal(t, KindExists, k)

	_, err = applyDSChange(cur, DSChange{Add: []DSInput{dsIn("3")}}, 2)
	k, v := dsErr(t, err)
	assert.Equal(t, KindPolicy, k)
	assert.Equal(t, "secDNS:dsData", v)

	got, err = applyDSChange(cur, DSChange{Add: []DSInput{dsIn("3")}}, 0)
	require.NoError(t, err)
	assert.Equal(t, []DSRecord{a, b, c}, got)
	assert.Equal(t, []DSRecord{a, b}, cur, "input not mutated")
}
