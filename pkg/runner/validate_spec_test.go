//go:build unit

package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
	"github.com/riftcell/epp-test/pkg/runner"
)

func writeScn(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

func TestValidateSpecScalar(t *testing.T) {
	s, err := runner.LoadScenario(writeScn(t, "name: n\nvalidate: warn\nsteps: []\n"))
	require.NoError(t, err)
	require.NotNil(t, s.Validate)
	assert.Equal(t, registrar.ValidateWarn, s.Validate.Requests)
	assert.Equal(t, registrar.ValidateWarn, s.Validate.Responses)

	s, err = runner.LoadScenario(writeScn(t, "name: n\nsteps: []\n"))
	require.NoError(t, err)
	assert.Nil(t, s.Validate)
}

func TestValidateSpecMap(t *testing.T) {
	s, err := runner.LoadScenario(writeScn(t, "name: n\nvalidate: {requests: reject, responses: warn}\nsteps: []\n"))
	require.NoError(t, err)
	assert.Equal(t, registrar.ValidateReject, s.Validate.Requests)
	assert.Equal(t, registrar.ValidateWarn, s.Validate.Responses)

	_, err = runner.LoadScenario(writeScn(t, "name: n\nvalidate: {bogus: warn}\nsteps: []\n"))
	require.Error(t, err)
}

func TestValidateSpecBadMode(t *testing.T) {
	p := writeScn(t, "name: n\nvalidate: strict\nsteps: []\n")
	_, err := runner.LoadScenario(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse scenario "+p)
	assert.Contains(t, err.Error(), `validate: unknown mode "strict" (want off, warn or reject)`)
}

// valReg is a registrar that records validation specs and raises a warning on each check.
type valReg struct {
	registrar.Registrar
	name string
	got  registrar.Validation
	warn func(*registrar.SchemaError)
	rest bool
}

func (v *valReg) Name() string { return v.name }
func (v *valReg) SetValidation(val registrar.Validation, w func(*registrar.SchemaError)) func() {
	v.got, v.warn = val, w
	return func() { v.rest = true }
}
func (v *valReg) CheckDomain(context.Context, ...string) ([]registrar.DomainResult, error) {
	if v.warn != nil {
		v.warn(&registrar.SchemaError{Direction: "request", Element: "name", Reason: "too short"})
	}
	return []registrar.DomainResult{{Name: "a.example", Available: nil}}, nil
}

const valScenario = `name: val
validate: warn
overrides:
  strict:
    validate: {requests: reject, responses: off}
steps:
  - name: chk
    op: check_domain
    params: {names: [a.example]}
`

func TestValidateOverridePerRegistrar(t *testing.T) {
	p := writeScn(t, valScenario)
	base := &valReg{name: "other"}
	t.Run("base", func(t *testing.T) { runner.RunScenario(t, p, base) })
	assert.Equal(t, registrar.Validation{Requests: registrar.ValidateWarn, Responses: registrar.ValidateWarn}, base.got)
	assert.True(t, base.rest, "restored in cleanup")

	strict := &valReg{name: "strict"}
	t.Run("strict", func(t *testing.T) { runner.RunScenario(t, p, strict) })
	assert.Equal(t, registrar.Validation{Requests: registrar.ValidateReject, Responses: registrar.ValidateOff}, strict.got)
	runner.Flush()
}

func TestStepWarningsInReport(t *testing.T) {
	runner.Flush()
	p := writeScn(t, valScenario)
	t.Run("run", func(t *testing.T) { runner.RunScenario(t, p, &valReg{name: "other"}) })
	res := runner.Flush()
	require.Len(t, res, 1)
	require.Len(t, res[0].Steps, 1)
	require.Len(t, res[0].Steps[0].Warnings, 1)
	assert.Contains(t, res[0].Steps[0].Warnings[0], "epp schema request: name: too short")
}
