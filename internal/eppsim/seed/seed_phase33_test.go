//go:build unit

package seed

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func p33Opts(mod func(*store.Options)) store.Options {
	o := store.Options{Clock: simtime.New(start), Seed: 1, HostAttr: true, WithdrawRegistrar: "nic.at", TransferWindow: 1}
	if mod != nil {
		mod(&o)
	}
	return o
}

const p33Head = `
contacts:
  - {id: ctc1, clID: reg-a, crDate: 2025-06-01T00:00:00Z, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: DE}}]}
  - {id: ctc2, clID: reg-b, crDate: 2025-06-01T00:00:00Z, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: DE}}]}
`

const p33Seed = p33Head + `
domains:
  - name: attr.example
    clID: reg-a
    registrant: ctc1
    crDate: 2025-06-01T00:00:00Z
    exDate: 2026-06-01T00:00:00Z
    nsAttr:
      - {name: ns1.attr.example, addrs: ["192.0.2.1"]}
      - {name: ns2.other.net}
  - {name: wd.example, clID: nic.at, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z, withdrawn: true, zd: false}
  - {name: tr.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z}
transfers:
  - domain: tr.example
    to: reg-b
    nackReason: 3
    ext:
      ns: [ns1.other.net]
      nsAttr: []
      registrant: ctc2
      contacts: [{id: ctc2, type: tech}]
      nsEntry: [ns9.other.net]
`

func TestPhase33SeedRoundTrip(t *testing.T) {
	s, err := Parse("x.yaml", []byte(p33Seed))
	require.NoError(t, err)
	snap, err := s.Check(start, p33Opts(nil))
	require.NoError(t, err)
	r1 := store.New(p33Opts(nil))
	require.NoError(t, r1.Load(snap))
	snap1 := r1.Snapshot()
	require.NoError(t, r1.CheckInvariants())

	data, err := yaml.Marshal(FromSnapshot(snap1, false))
	require.NoError(t, err)
	for _, k := range []string{"nsAttr:", "withdrawn: true", "zd: false", "nackReason: 3", "nsEntry:"} {
		assert.Contains(t, string(data), k)
	}
	back, err := Parse("e.yaml", data)
	require.NoError(t, err)
	snap2, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(p33Opts(nil))
	require.NoError(t, r2.Load(snap2))
	assert.Equal(t, snap1.Domains, r2.Snapshot().Domains)
	assert.Equal(t, snap1.Transfers, r2.Snapshot().Transfers)
}

func TestPhase33SeedChecks(t *testing.T) {
	cases := map[string]struct {
		seed, want string
		mod        func(*store.Options)
	}{
		"nsAttr hostAttr off": {p33Seed, "host attr", func(o *store.Options) { o.HostAttr = false }},
		"withdrawn wrong clID": {p33Head + `
domains:
  - {name: wd.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z, withdrawn: true}
`, "withdrawn", nil},
		"zd without withdrawn": {p33Head + `
domains:
  - {name: wd.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z, zd: true}
`, "zd requires withdrawn", nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := Parse("x.yaml", []byte(c.seed))
			require.NoError(t, err)
			_, err = s.Check(start, p33Opts(c.mod))
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func TestPhase33OldSeedUnchanged(t *testing.T) {
	s, err := Parse("x.yaml", []byte(p33Head+"domains:\n  - {name: a.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z}\n"))
	require.NoError(t, err)
	snap, err := s.Check(start, p33Opts(nil))
	require.NoError(t, err)
	data, err := yaml.Marshal(FromSnapshot(snap, false))
	require.NoError(t, err)
	for _, k := range []string{"nsAttr", "withdrawn", "zd", "nackReason", "ext"} {
		assert.NotContains(t, string(data), k)
	}
}

func TestPhase33EmptyContactAuthInfo(t *testing.T) {
	s, err := Parse("x.yaml", []byte(p33Head))
	require.NoError(t, err)
	snap, err := s.Check(start, p33Opts(func(o *store.Options) { o.AllowEmptyContactAuthInfo = true }))
	require.NoError(t, err)
	r := store.New(p33Opts(func(o *store.Options) { o.AllowEmptyContactAuthInfo = true }))
	require.NoError(t, r.Load(snap))
	assert.Empty(t, r.Snapshot().Contacts[0].AuthInfo)
	data, err := yaml.Marshal(FromSnapshot(r.Snapshot(), true))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "authInfo")
}
