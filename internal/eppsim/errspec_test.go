//go:build unit

package eppsim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestStoreErrSpecNewKinds(t *testing.T) {
	s := storeErrSpec(&store.Error{Kind: store.KindProhibited, Value: "clientUpdateProhibited", Reason: "r"})
	assert.Equal(t, result.CodeStatusProhibits, s.Code)
	assert.Equal(t, "clientUpdateProhibited", s.Value)
	s = storeErrSpec(&store.Error{Kind: store.KindUnimplemented, Value: "domain:hostAttr", Reason: "r"})
	assert.Equal(t, result.CodeUnimplementedOption, s.Code)
}

func TestStoreErrSpecTransferKinds(t *testing.T) {
	for kind, want := range map[store.Kind]result.Code{
		store.KindNotEligible:     result.CodeNotEligibleForTransfer,
		store.KindPendingTransfer: result.CodePendingTransfer,
		store.KindNotPending:      result.CodeNotPendingTransfer,
	} {
		s := storeErrSpec(&store.Error{Kind: kind, Value: "v", Reason: "r"})
		assert.Equal(t, want, s.Code)
		assert.Equal(t, "v", s.Value)
		assert.Equal(t, "r", s.Reason)
	}
}

func TestTransferDispatchWire(t *testing.T) {
	s := New(Config{})
	addr := startServer(t, s)
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginAs("reg-a", "pw", "L1")), `code="1000"`)
	ensureRegistrant(t, c)

	got := roundTrip(t, c, domTransfer("missing.example", "query", "", "", "", "T1"))
	assert.Contains(t, got, `code="2303"`)

	got = roundTrip(t, c, objCmd("contact", "transfer", "<contact:id>regc1</contact:id>", "T2"))
	assert.Contains(t, got, `code="2101"`)
	assert.Contains(t, got, "<epp:undef>contact:transfer</epp:undef>")
	got = roundTrip(t, c, objCmd("host", "transfer", "<host:name>ns1.example.com</host:name>", "T3"))
	assert.Contains(t, got, `code="2101"`)
	assert.Contains(t, got, "<epp:undef>host:transfer</epp:undef>")

	got = roundTrip(t, c, domTransfer("a.example", "", "", "", "", "T4"))
	assert.Contains(t, got, `code="2001"`)
	assert.Contains(t, got, "<epp:undef>op</epp:undef>")
	got = roundTrip(t, c, domTransfer("a.example", "steal", "", "", "", "T5"))
	assert.Contains(t, got, `code="2001"`)
	assert.Contains(t, got, "<epp:undef>steal</epp:undef>")

	require.Contains(t, roundTrip(t, c, domCreate("plain.example", "T6")), `code="1000"`)
	got = roundTrip(t, c, domInfo("plain.example", "", "", "T7"))
	assert.Contains(t, got, `code="1000"`)
	assert.False(t, strings.Contains(got, "<domain:trDate>"), got)
}
