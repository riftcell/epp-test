//go:build unit

package fault_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/fault"
)

func TestParseDelaySpec(t *testing.T) {
	d, err := fault.ParseDelaySpec("response_delay", "500ms")
	require.NoError(t, err)
	assert.Equal(t, fault.DelaySpec{Min: 500 * time.Millisecond, Max: 500 * time.Millisecond}, d)
	assert.False(t, d.IsRange())

	d, err = fault.ParseDelaySpec("response_delay", "50ms-500ms")
	require.NoError(t, err)
	assert.Equal(t, fault.DelaySpec{Min: 50 * time.Millisecond, Max: 500 * time.Millisecond}, d)
	assert.True(t, d.IsRange())

	d, err = fault.ParseDelaySpec("response_delay", "")
	require.NoError(t, err)
	assert.Equal(t, fault.DelaySpec{}, d)

	for _, bad := range []string{"500ms-50ms", "-5s", "50ms-", "abc"} {
		_, err := fault.ParseDelaySpec("response_delay", bad)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "response_delay", bad)
	}
	_, err = fault.ParseDelaySpec("response_delay", "abc")
	assert.EqualError(t, err, `response_delay: time: invalid duration "abc"`)
}

func TestParseSplitWrites(t *testing.T) {
	s, ok, err := fault.ParseSplitWrites("split_writes", "5")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, fault.SplitSpec{Bytes: 5}, s)

	s, ok, err = fault.ParseSplitWrites("split_writes", "5,20ms")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, fault.SplitSpec{Bytes: 5, Delay: 20 * time.Millisecond}, s)

	_, ok, err = fault.ParseSplitWrites("split_writes", "")
	require.NoError(t, err)
	assert.False(t, ok)

	for _, bad := range []string{"0", "5,-1s", "x", "5,zz"} {
		_, _, err := fault.ParseSplitWrites("split_writes", bad)
		assert.Error(t, err, bad)
	}
}

func TestParseProfile(t *testing.T) {
	_, err := fault.ParseProfile([]byte("bogus: 1\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bogus")

	p, err := fault.ParseProfile(nil)
	require.NoError(t, err)
	assert.Equal(t, "", p.ResponseDelay)

	p, err = fault.ParseProfile([]byte(`{"response_delay":"1s"}`))
	require.NoError(t, err)
	assert.Equal(t, "1s", p.ResponseDelay)

	_, err = fault.ParseProfile([]byte("response_delay: abc\n"))
	require.Error(t, err)
}

func TestLegacyFixtureParses(t *testing.T) {
	data, err := os.ReadFile("../../cmd/mock-epp-server/testdata/compat/v1.4.0-legacy-fault.yaml")
	require.NoError(t, err)
	p, err := fault.ParseProfile(data)
	require.NoError(t, err)
	assert.Equal(t, "flap", p.LoginMode)
	assert.Len(t, p.PerOp, 4)

	path := t.TempDir() + "/f.yaml"
	require.NoError(t, os.WriteFile(path, data, 0o600))
	_, err = fault.LoadProfile(path)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(path, []byte("nope: 1\n"), 0o600))
	_, err = fault.LoadProfile(path)
	require.NoError(t, err) // v1.4 behaviour: unknown keys ignored
	_, err = fault.LoadProfileStrict(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope")
}

func TestParseProfileJSON(t *testing.T) {
	_, err := fault.ParseProfileJSON([]byte(`{"x":1}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"x"`)
}

func TestProfileRoundTripYAMLToJSON(t *testing.T) {
	var p fault.FaultProfile
	require.NoError(t, yaml.Unmarshal([]byte("response_delay: 50ms-500ms\nlogins: [a]\nper_op:\n  - match: poll\n    delay: 1s-2s\n    logins: [b]\n    malformed_frame: garbage\n"), &p))
	b, err := jsonMarshal(p)
	require.NoError(t, err)
	q, err := fault.ParseProfileJSON(b)
	require.NoError(t, err)
	assert.Equal(t, "50ms-500ms", q.ResponseDelay)
	assert.Equal(t, []string{"a"}, q.Logins)
	assert.Equal(t, "1s-2s", q.PerOp[0].Delay)
	assert.Equal(t, "garbage", q.PerOp[0].MalformedFrame)
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		p    fault.FaultProfile
		want string
	}{
		{"login_mode", fault.FaultProfile{LoginMode: "x"}, "login_mode"},
		{"disconnect_at", fault.FaultProfile{DisconnectAt: "x"}, "disconnect_at"},
		{"malformed", fault.FaultProfile{MalformedFrame: "x"}, "malformed_frame"},
		{"per_op malformed", fault.FaultProfile{PerOp: []fault.PerOpRule{{MalformedFrame: "x"}}}, "per_op[0].malformed_frame"},
		{"neg after", fault.FaultProfile{DisconnectAfter: -1}, "disconnect_after"},
		{"neg fail", fault.FaultProfile{LoginFailCount: -1}, "login_fail_count"},
		{"logins+connect_delay", fault.FaultProfile{Logins: []string{"a"}, ConnectDelay: "1s"}, "connect_delay cannot be limited to logins"},
		{"logins+disconnect_at", fault.FaultProfile{Logins: []string{"a"}, DisconnectAt: "pre-greeting"}, "disconnect_at cannot be limited to logins"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.p.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	ok := fault.FaultProfile{LoginMode: "flap", MalformedFrame: "length_huge", Logins: []string{"a"}}
	assert.NoError(t, ok.Validate())
}

func TestValidateRRI(t *testing.T) {
	for _, k := range []string{"invalid_xml", "garbage"} {
		p := fault.FaultProfile{MalformedFrame: k}
		err := p.ValidateRRI()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "malformed_frame")
		p = fault.FaultProfile{PerOp: []fault.PerOpRule{{MalformedFrame: k}}}
		require.Error(t, p.ValidateRRI())
	}
	p := fault.FaultProfile{MalformedFrame: "zero_length"}
	assert.NoError(t, p.ValidateRRI())
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
