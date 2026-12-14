//go:build unit

package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
)

func TestAssertExpectCodes(t *testing.T) {
	exp := &Expect{Codes: []int{1000, 2301}}

	ok, err := assertExpect(exp, nil, nil)
	assert.True(t, ok)
	assert.NoError(t, err)

	ok, err = assertExpect(exp, nil, &registrar.EPPError{Code: 2301})
	assert.True(t, ok)
	assert.NoError(t, err)

	ok, err = assertExpect(exp, nil, &registrar.EPPError{Code: 2303})
	assert.False(t, ok)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "1000, 2301")
}

func TestLoadScenarioRejectsCodeAndCodes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(`name: x
steps:
  - name: s1
    op: check_domain
    expect:
      code: 1000
      codes: [1000, 2301]
`), 0o600))
	_, err := LoadScenario(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "set either code or codes")
}

func writeCreateScenario(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(`name: opt_scn
steps:
  - name: mk
    op: create_domain
    params:
      name: plain.example
      period: 1
    expect:
      code: 1000
`), 0o600))
	return p
}

func TestRunScenarioWithOptions(t *testing.T) {
	Flush()
	p := writeCreateScenario(t)

	stub := &stubRegistrar{}
	RunScenarioWithOptions(t, p, stub, Options{NoRunIDPrefix: true, ResultName: "opt_scn (sim)"})
	assert.Equal(t, "plain.example", stub.createDomainReq.Name)
	res := Flush()
	require.Len(t, res, 1)
	assert.Equal(t, "opt_scn (sim)", res[0].Name)

	stub = &stubRegistrar{}
	RunScenario(t, p, stub)
	assert.NotEqual(t, "plain.example", stub.createDomainReq.Name)
	assert.Contains(t, stub.createDomainReq.Name, "-plain.example")
	res = Flush()
	require.Len(t, res, 1)
	assert.Equal(t, "opt_scn", res[0].Name)
}
