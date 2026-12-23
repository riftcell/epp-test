//go:build unit

package eppsim

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

const wantHostInfo = `<host:infData xmlns:host="urn:ietf:params:xml:ns:host-1.0"><host:name>ns1.example.com</host:name><host:roid>H1-MOCK</host:roid><host:status s="ok"/><host:addr ip="v4">192.0.2.1</host:addr><host:addr ip="v6">2001:db8::1</host:addr><host:clID>reg-a</host:clID><host:crID>reg-a</host:crID><host:crDate>2026-01-15T10:00:00Z</host:crDate></host:infData>`

func TestHostLifecycle(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, domCreate("example.com", "D-1")), `code="1000"`)

	got := roundTrip(t, c, hostCreate("ns1.example.com", "H-1", "2001:db8::1", "192.0.2.1"))
	assert.Contains(t, got, `<host:name>ns1.example.com</host:name><host:crDate>2026-01-15T10:00:00Z</host:crDate>`)
	assert.Contains(t, roundTrip(t, c, hostCheck("ns1.example.com", "K-1")), `<host:name avail="0">ns1.example.com</host:name>`)
	assert.Contains(t, roundTrip(t, c, hostInfo("ns1.example.com", "I-1")), wantHostInfo)

	assert.Contains(t, roundTrip(t, c, hostUpdate("ns1.example.com", `<host:rem><host:addr ip="v4">192.0.2.1</host:addr></host:rem>`, "U-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, hostUpdate("ns1.example.com", `<host:rem><host:addr ip="v6">2001:db8::1</host:addr></host:rem>`, "U-2")), `code="2305"`)
	assert.Contains(t, roundTrip(t, c, objCmd("host", "delete", `<host:name>ns1.example.com</host:name>`, "X-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, hostInfo("ns1.example.com", "I-2")), `code="2303"`)
}

func TestHostGlueRules(t *testing.T) {
	addr := statefulAddr(t, fixedCfg(t))
	a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
	ensureRegistrant(t, a)
	require.Contains(t, roundTrip(t, a, domCreate("example.com", "D-1")), `code="1000"`)

	got := roundTrip(t, a, hostCreate("ns2.example.com", "G-1"))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, `<epp:undef>host:addr</epp:undef>`)
	assert.Contains(t, roundTrip(t, b, hostCreate("ns3.example.com", "G-2", "192.0.2.1")), `code="2201"`)
	got = roundTrip(t, a, hostCreate("ns1.other.com", "G-3", "192.0.2.1"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>other.com</epp:undef>`)

	assert.Contains(t, roundTrip(t, a, hostCreate("ns1.foo.net", "G-4")), `code="1000"`)
	assert.Contains(t, roundTrip(t, a, hostCreate("ns2.foo.net", "G-5", "192.0.2.5")), `code="2306"`)
	assert.Contains(t, roundTrip(t, a, hostUpdate("ns1.foo.net", `<host:add><host:addr ip="v4">192.0.2.6</host:addr></host:add>`, "G-6")), `code="2306"`)

	bad := objCmd("host", "create", `<host:name>ns4.example.com</host:name><host:addr ip="v6">192.0.2.1</host:addr>`, "G-7")
	assert.Contains(t, roundTrip(t, a, bad), `code="2005"`)

	cfg := fixedCfg(t)
	cfg.ServedTLDs = []string{"net"}
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	got = roundTrip(t, c, hostCreate("ns1.bar.net", "G-8", "192.0.2.1"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>bar.net</epp:undef>`)
}

func TestHostNormalisation(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, domCreate("example.com", "D-1")), `code="1000"`)
	got := roundTrip(t, c, hostCreate("NS2.EXAMPLE.COM", "N-1", "192.0.2.2"))
	assert.Contains(t, got, `<host:name>ns2.example.com</host:name>`)
	assert.Contains(t, roundTrip(t, c, hostInfo("ns2.Example.com", "N-2")), `code="1000"`)

	require.Contains(t, roundTrip(t, c, domCreate("münchen.example", "D-2")), `code="1000"`)
	got = roundTrip(t, c, hostCreate("ns1.münchen.example", "N-3", "192.0.2.3"))
	assert.Contains(t, got, `<host:name>ns1.xn--mnchen-3ya.example</host:name>`)
}

func TestDeterministicObjectTranscript(t *testing.T) {
	script := func(t *testing.T) string {
		c, err := net.Dial("tcp", statefulAddr(t, fixedCfg(t)))
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
		require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
		g, err := frame.ReadFrame(c)
		require.NoError(t, err)
		var sb strings.Builder
		sb.Write(g)
		for _, f := range []string{
			loginAs("reg-a", "pw", "T-0"),
			validContact("regc1", "T-0b"),
			domCreate("example.com", "T-1"),
			validContact("CID-1", "T-2"),
			hostCreate("ns1.example.com", "T-3", "192.0.2.1"),
			contactInfo("CID-1", "", "T-4"),
			hostInfo("ns1.example.com", "T-5"),
			validContact("CID-1", "T-6"),
			contactUpdate("CID-1", `<contact:chg><contact:email>n@example.com</contact:email></contact:chg>`, "T-7"),
			domCheck("example.com", "T-8"),
			contactCheck("CID-1", "T-9"),
			hostCheck("ns1.example.com", "T-10"),
		} {
			sb.WriteString(roundTrip(t, c, f))
		}
		return sb.String()
	}
	a, b := script(t), script(t)
	assert.Equal(t, a, b)
	var ids []string
	for _, m := range svTRIDRe.FindAllStringSubmatch(a, -1) {
		ids = append(ids, m[1])
	}
	want := make([]string, 12)
	for i := range want {
		want[i] = "mock-" + strconv.Itoa(i+1)
	}
	assert.Equal(t, want, ids)
}
