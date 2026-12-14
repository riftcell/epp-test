//go:build unit

package record

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
)

func TestAllKnownNamespacesClassified(t *testing.T) {
	uris := []string{
		command.NSDomain, command.NSContact, command.NSHost, command.NSSecDNS, command.NSSecDNS10, command.NSRGP,
		command.NSFee, command.NSNicatVerification, command.NSEuridContactExt, command.NSDomainrobot,
		"urn:ietf:params:xml:ns:epp-1.0",
	}
	for _, name := range []string{"nicat", "internetx", "eurid"} {
		p, err := profile.Get(name)
		require.NoError(t, err)
		uris = append(uris, p.ExtURIs()...)
	}
	known := map[string]bool{}
	for _, k := range KnownNamespaces() {
		known[k] = true
	}
	for _, u := range uris {
		assert.True(t, known[u], "namespace %s is not in the redaction allow-list", u)
	}
}

func TestFeeSchemaHasNoDateTime(t *testing.T) {
	b, err := os.ReadFile("../../../third_party/internetx/rfc8748_fee_extension.xsd")
	require.NoError(t, err)
	assert.False(t, strings.Contains(string(b), `type="dateTime"`), "fee-1.0 gained a dateTime element: classify it DATE (A-06)")
}

func TestClassLookups(t *testing.T) {
	cases := []struct {
		ns, el string
		want   class
		found  bool
	}{
		{command.NSDomain, "pw", clPW, true},
		{command.NSContact, "email", clPIIEmail, true},
		{command.NSContact, "cc", clKeep, true},
		{eppNS, "clTRID", clKeep, true},
		{command.NSRGP, "resReason", clRed, true},
		{command.NSFee, "balance", clMoney, true},
		{command.NSDomain, "frobnicate", 0, false},
	}
	for _, c := range cases {
		got, ok := rulesByURI[c.ns].elemClass(c.el)
		assert.Equal(t, c.found, ok, c.el)
		if ok {
			assert.Equal(t, c.want, got, c.el)
		}
	}
	assert.Len(t, KnownNamespaces(), len(allowList))
}
