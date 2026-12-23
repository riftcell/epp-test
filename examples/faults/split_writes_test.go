//go:build unit

package faults_test

import (
	"encoding/binary"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// splitWrites writes every frame, header included, in pieces of at most 4 bytes with a 5ms pause
// between pieces (FAULT-09).
const splitWrites = `split_writes: "4,5ms"
`

// recordingConn records the size of every Read, which shows where the server's pieces landed.
type recordingConn struct {
	net.Conn
	sizes []int
}

func (r *recordingConn) Read(b []byte) (int, error) {
	n, err := r.Conn.Read(b)
	if n > 0 {
		r.sizes = append(r.sizes, n)
	}
	return n, err //nolint:wrapcheck // test helper, passes the error through
}

func TestSplitWritesGreeting(t *testing.T) {
	p, err := fault.ParseProfile([]byte(splitWrites))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))

	conn := dialSim(t, sim)
	rec := &recordingConn{Conn: conn}

	// Read the greeting with large reads: a TLS record boundary ends every Read, so each Read
	// returns one server write.
	buf := make([]byte, 4096)
	var got []byte
	for len(got) < 4 || len(got) < int(binary.BigEndian.Uint32(got[:4])) {
		n, rerr := rec.Read(buf)
		require.NoError(t, rerr)
		got = append(got, buf[:n]...)
	}
	assert.Contains(t, string(got[4:]), "<greeting>")
	require.Greater(t, len(rec.sizes), 10, "the greeting arrived in many small reads")
	for _, n := range rec.sizes {
		assert.LessOrEqual(t, n, 4)
	}
}
