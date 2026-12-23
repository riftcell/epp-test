//go:build unit

package faults_test

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// perOpMalformed corrupts only the response to domain:create (FAULT-07).
const perOpMalformed = `per_op:
  - match: domain:create
    malformed_frame: truncate_close
`

// TestMalformedKindsOnWire reads the exact bytes of each malformed-frame kind (FAULT-06, FAULT-10).
// The login response is never corrupted; the global kind fires on the first command after it.
func TestMalformedKindsOnWire(t *testing.T) {
	for _, kind := range []string{"length_overflow", "length_huge", "zero_length", "short_header", "truncate_close"} {
		t.Run(kind, func(t *testing.T) {
			p, err := fault.ParseProfile([]byte("malformed_frame: " + kind + "\n"))
			require.NoError(t, err)
			sim := startSim(t, eppmock.WithFaultProfile(p))
			conn, resp := loginAs(t, sim, "reg-a")
			require.Contains(t, resp, `code="1000"`)

			require.NoError(t, eppmock.WriteFrame(conn, []byte(checkXML("a.example"))))
			got := readAllBytes(t, conn)

			switch kind {
			case "length_huge":
				assert.Equal(t, []byte{0xFF, 0xFF, 0xFF, 0xFF}, got)
			case "zero_length":
				assert.Equal(t, []byte{0, 0, 0, 0}, got)
			case "short_header":
				assert.Len(t, got, 2)
			case "length_overflow":
				// EPP header counts itself: the header claims 100 bytes more than the body holds.
				require.GreaterOrEqual(t, len(got), 4)
				claimed := int(binary.BigEndian.Uint32(got[:4]))
				assert.Equal(t, len(got)+100, claimed)
			case "truncate_close":
				// Valid header, then half of the body, then the connection closes.
				require.GreaterOrEqual(t, len(got), 4)
				claimed := int(binary.BigEndian.Uint32(got[:4]))
				body := claimed - 4
				assert.Equal(t, body/2, len(got)-4)
			}
		})
	}
}

func TestPerOpMalformedFrame(t *testing.T) {
	p, err := fault.ParseProfile([]byte(perOpMalformed))
	require.NoError(t, err)
	sim := startSim(t, eppmock.WithFaultProfile(p))
	conn, resp := loginAs(t, sim, "reg-a")
	require.Contains(t, resp, `code="1000"`)

	// domain:check does not match the rule and comes back intact.
	assert.Contains(t, send(t, conn, checkXML("a.example")), `code="1000"`)

	// domain:create matches: the response is cut in half and the connection closes.
	require.NoError(t, eppmock.WriteFrame(conn, []byte(createXML("new.example"))))
	got := readAllBytes(t, conn)
	require.GreaterOrEqual(t, len(got), 4)
	claimed := int(binary.BigEndian.Uint32(got[:4]))
	assert.Less(t, len(got), claimed, "frame must be shorter than its header claims")
}
