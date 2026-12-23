//go:build unit

package fault_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

type recWriter struct {
	sizes []int
	buf   bytes.Buffer
}

func (r *recWriter) Write(p []byte) (int, error) {
	r.sizes = append(r.sizes, len(p))
	return r.buf.Write(p)
}

func TestSplitWrite(t *testing.T) {
	buf := []byte("0123456789")
	r := &recWriter{}
	require.NoError(t, fault.SplitWrite(r, buf, fault.SplitSpec{Bytes: 3}))
	assert.Equal(t, []int{3, 3, 3, 1}, r.sizes)
	assert.Equal(t, buf, r.buf.Bytes())
}

func TestSplitWriteDelayBetweenOnly(t *testing.T) {
	r := &recWriter{}
	start := time.Now()
	require.NoError(t, fault.SplitWrite(r, []byte("abcd"), fault.SplitSpec{Bytes: 2, Delay: 40 * time.Millisecond}))
	el := time.Since(start)
	assert.GreaterOrEqual(t, el, 40*time.Millisecond)
	assert.Less(t, el, 78*time.Millisecond)
}

func TestEngineSplitSpec(t *testing.T) {
	e := newEngine(t, fault.FaultProfile{SplitWrites: "4,5ms"})
	s, ok := e.SplitSpec()
	assert.True(t, ok)
	assert.Equal(t, fault.SplitSpec{Bytes: 4, Delay: 5 * time.Millisecond}, s)

	e = newEngine(t, fault.FaultProfile{SplitWrites: "4", Logins: []string{"a"}})
	_, ok = e.SplitSpec()
	assert.False(t, ok)
	e.SetLogin("a")
	_, ok = e.SplitSpec()
	assert.True(t, ok)

	_, ok = newEngine(t, fault.FaultProfile{}).SplitSpec()
	assert.False(t, ok)
}
