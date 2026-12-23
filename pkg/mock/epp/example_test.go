//go:build unit

package epp_test

import (
	"fmt"

	"github.com/riftcell/epp-test/pkg/mock/epp"
)

// exampleStub is a minimal testing.TB stub for use in Example functions.
// It panics on Fatal (surfacing failures as panics) and accumulates Cleanup
// functions to be run explicitly at the end of the Example.
type exampleStub struct {
	cleanups []func()
}

func (s *exampleStub) Helper()           {}
func (s *exampleStub) Fatal(args ...any) { panic(fmt.Sprint(args...)) }
func (s *exampleStub) Cleanup(f func())  { s.cleanups = append(s.cleanups, f) }
func (s *exampleStub) runCleanup() {
	for i := len(s.cleanups) - 1; i >= 0; i-- {
		s.cleanups[i]()
	}
}

// ExampleMockEPPServer demonstrates creating an in-process EPP mock server.
// In a real test function pass *testing.T instead of exampleStub.
func ExampleMockEPPServer() {
	tb := &exampleStub{}
	defer tb.runCleanup()

	srv := epp.NewMockEPPServer(tb)
	fmt.Println(srv.Addr() != "")
	// Output: true
}

// ExampleNewSimServer demonstrates the stateful simulator: seed it, move the clock, then Reset.
// In a real test function pass *testing.T instead of exampleStub.
func ExampleNewSimServer() {
	tb := &exampleStub{}
	defer tb.runCleanup()

	sim := epp.NewSimServer(tb, epp.WithSeedYAML([]byte("domains: []\n")))
	now, _ := sim.AdvanceBy("+1y")
	fmt.Println(now.Year())
	_ = sim.Reset()
	fmt.Println(sim.Now().Year())
	// Output:
	// 2027
	// 2026
}

// ExampleState_Domain reads a seeded domain back through the typed lookup on the exported State.
// In a real test function pass *testing.T instead of exampleStub.
func ExampleState_Domain() {
	tb := &exampleStub{}
	defer tb.runCleanup()

	sim := epp.NewSimServer(tb, epp.WithSeedYAML([]byte(exampleDomainSeed)))
	st, _ := sim.State("")
	d, ok := st.Domain("a.example")
	fmt.Println(ok, d.ClID)
	// Output: true reg-a
}

const exampleDomainSeed = `
contacts:
  - id: con1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: a.example
    clID: reg-a
    registrant: con1
    authInfo: s3cretAuth
`
