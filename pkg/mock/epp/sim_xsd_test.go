//go:build unit

package epp_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/epp"
)

type xsdFakeTB struct {
	mu    sync.Mutex
	calls []string
}

func (f *xsdFakeTB) Helper() {}
func (f *xsdFakeTB) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}
func (f *xsdFakeTB) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

// A fixture serves a response with no trID; it is checked only with the replayed sub-option.
const fxBadResponse = `version: 1
fixtures:
  - name: bad
    match: {command: "domain:info"}
    respond:
      xml: |
        <?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>raw</msg></result></response></epp>
`

// validInfo uses a clTRID of 3+ chars: a schema-invalid request would have its response skipped.
const validInfo = eppOpen + `<info><domain:info xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name></domain:info></info>` + `<clTRID>info-0001</clTRID></command></epp>`

func TestSimValidateResponsesReportsInvalidFrame(t *testing.T) {
	ft := &xsdFakeTB{}
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)), epp.WithFixturesYAML([]byte(fxBadResponse)),
		epp.WithValidateResponses(ft), epp.WithValidateReplayedResponses())
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Contains(t, c.mustSend(validInfo), `code="1000"`)
	require.Equal(t, 1, ft.n())
	assert.Contains(t, ft.calls[0], "mock sent schema-invalid response")
	assert.Contains(t, ft.calls[0], "trID")
}

func TestSimValidateResponsesIgnoresFixtureByDefault(t *testing.T) {
	ft := &xsdFakeTB{}
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)), epp.WithFixturesYAML([]byte(fxBadResponse)), epp.WithValidateResponses(ft))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	c.mustSend(validInfo)
	assert.Equal(t, 0, ft.n())
}
