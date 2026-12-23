//go:build unit

package admin

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const latencySample = `# HELP epp_mock_command_duration_seconds Command latency.
# TYPE epp_mock_command_duration_seconds histogram
epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="5e-05"} 1
epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="0.001"} 2
epp_mock_command_duration_seconds_bucket{command="login",result_class="ok",le="+Inf"} 3
epp_mock_command_duration_seconds_sum{command="login",result_class="ok"} 1.5e-03
epp_mock_command_duration_seconds_count{command="login",result_class="ok"} 3
epp_mock_command_duration_seconds_bucket{command="domain:create",result_class="client_error",le="+Inf"} 4
epp_mock_command_duration_seconds_sum{command="domain:create",result_class="client_error"} 0.2
epp_mock_command_duration_seconds_count{command="domain:create",result_class="client_error"} 4
epp_mock_other_total{command="x"} 9

`

func TestParseLatency(t *testing.T) {
	snap, err := ParseLatency([]byte(latencySample))
	require.NoError(t, err)
	require.Len(t, snap.Series, 2)
	assert.Equal(t, "domain:create", snap.Series[0].Command)
	assert.Equal(t, "login", snap.Series[1].Command)
	login := snap.Series[1]
	require.Len(t, login.Buckets, 3)
	assert.InDelta(t, 0.00005, login.Buckets[0].UpperBound, 1e-12)
	assert.True(t, math.IsInf(login.Buckets[2].UpperBound, 1))
	assert.Equal(t, uint64(3), login.Buckets[2].Count)
	assert.Equal(t, uint64(3), login.Count)
	assert.InDelta(t, 0.0015, login.Sum, 1e-12)
}

func TestParseLatencyLabelOrder(t *testing.T) {
	txt := `epp_mock_command_duration_seconds_bucket{le="+Inf",result_class="ok",command="a \"q\" \\ b"} 2 1700000000
epp_mock_command_duration_seconds_bucket{le="0.5",result_class="ok",command="a \"q\" \\ b"} 1
`
	snap, err := ParseLatency([]byte(txt))
	require.NoError(t, err)
	require.Len(t, snap.Series, 1)
	s := snap.Series[0]
	assert.Equal(t, `a "q" \ b`, s.Command)
	assert.Equal(t, 0.5, s.Buckets[0].UpperBound)
	assert.Equal(t, uint64(2), s.Count)

	empty, err := ParseLatency([]byte("# nothing\nfoo 1\n"))
	require.NoError(t, err)
	assert.Empty(t, empty.Series)
}

func TestParseLatencyMalformed(t *testing.T) {
	_, err := ParseLatency([]byte(`epp_mock_command_duration_seconds_sum{command="a",result_class="ok"} abc` + "\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "epp_mock_command_duration_seconds_sum")
}

func TestLatencyFind(t *testing.T) {
	snap, err := ParseLatency([]byte(latencySample))
	require.NoError(t, err)
	s, ok := snap.Find("domain:create", "client_error")
	require.True(t, ok)
	assert.Equal(t, uint64(4), s.Count)
	_, ok = snap.Find("nope", "ok")
	assert.False(t, ok)
}

func TestParseLatencyFamilyRRI(t *testing.T) {
	txt := `rri_mock_command_duration_seconds_bucket{action="CHPROV",result="success",le="0.001"} 1
rri_mock_command_duration_seconds_bucket{action="CHPROV",result="success",le="+Inf"} 2
rri_mock_command_duration_seconds_sum{action="CHPROV",result="success"} 0.004
rri_mock_command_duration_seconds_count{action="CHPROV",result="success"} 2
epp_mock_command_duration_seconds_count{command="login",result_class="ok"} 5
`
	snap, err := ParseLatencyFamily([]byte(txt), RRILatencyMetricName)
	require.NoError(t, err)
	ser, ok := snap.Find("CHPROV", "success")
	require.True(t, ok)
	assert.Equal(t, uint64(2), ser.Count)
	assert.InDelta(t, 0.004, ser.Sum, 1e-12)
	assert.Len(t, snap.Series, 1)
	epp, err := ParseLatency([]byte(txt))
	require.NoError(t, err)
	assert.Len(t, epp.Series, 1)
	assert.Equal(t, "login", epp.Series[0].Command)
}
