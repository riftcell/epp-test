//go:build unit

package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
)

type extStub struct {
	stubRegistrar
	secReq    registrar.SecDNSUpdate
	secCalled bool
	restoreOp string
	restoreNm string
	report    registrar.RestoreReport
}

func (s *extStub) UpdateSecDNS(_ context.Context, r registrar.SecDNSUpdate) (registrar.DomainResult, error) {
	s.secCalled = true
	s.secReq = r
	return registrar.DomainResult{}, nil
}

func (s *extStub) RestoreRequest(_ context.Context, n string) (registrar.DomainResult, error) {
	s.restoreOp, s.restoreNm = "request", n
	return registrar.DomainResult{}, nil
}

func (s *extStub) RestoreReport(_ context.Context, n string, r registrar.RestoreReport) (registrar.DomainResult, error) {
	s.restoreOp, s.restoreNm, s.report = "report", n, r
	return registrar.DomainResult{}, nil
}

func TestExecSecDNSDomain(t *testing.T) {
	s := &extStub{}
	_, err := opTable["secdns_domain"](context.Background(), s, map[string]any{
		"name":    "a.example",
		"add":     []any{map[string]any{"key_tag": 1, "alg": 13, "digest_type": 1, "digest": "ABCD"}},
		"rem_all": true,
		"urgent":  true,
	})
	require.NoError(t, err)
	assert.True(t, s.secCalled)
	assert.Equal(t, "a.example", s.secReq.Name)
	require.Len(t, s.secReq.Add, 1)
	assert.Equal(t, 13, s.secReq.Add[0].Alg)
	assert.True(t, s.secReq.RemAll)
	assert.True(t, s.secReq.Urgent)
}

func TestExecRestoreDomain(t *testing.T) {
	ctx := context.Background()
	s := &extStub{}
	_, err := opTable["restore_domain"](ctx, s, map[string]any{"name": "a.example", "op": "request"})
	require.NoError(t, err)
	assert.Equal(t, "request", s.restoreOp)

	_, err = opTable["restore_domain"](ctx, s, map[string]any{
		"name": "a.example", "op": "report", "pre_data": "pre", "post_data": "post",
		"del_time": "2026-01-02T03:04:05Z", "res_reason": "why", "statement1": "s1",
	})
	require.NoError(t, err)
	assert.Equal(t, "report", s.restoreOp)
	assert.Equal(t, 2026, s.report.DelTime.Year())
	assert.True(t, s.report.ResTime.IsZero())
	assert.Equal(t, "s1", s.report.Statements[0])
	assert.Equal(t, "", s.report.Statements[1])

	_, err = opTable["restore_domain"](ctx, s, map[string]any{"name": "a", "op": "bogus"})
	assert.Error(t, err)
	_, err = opTable["restore_domain"](ctx, s, map[string]any{"name": "a"})
	assert.Error(t, err)
	_, err = opTable["restore_domain"](ctx, s, map[string]any{"name": "a", "op": "report", "del_time": "nope"})
	assert.Error(t, err)
}

func TestUnsupportedOnPlainRegistrar(t *testing.T) {
	ctx := context.Background()
	s := &stubRegistrar{}
	_, err := opTable["secdns_domain"](ctx, s, map[string]any{"name": "a"})
	assert.ErrorIs(t, err, registrar.ErrUnsupported)
	_, err = opTable["restore_domain"](ctx, s, map[string]any{"name": "a", "op": "request"})
	assert.ErrorIs(t, err, registrar.ErrUnsupported)

	_, err = opTable["create_domain"](ctx, s, map[string]any{
		"name":   "a.example",
		"secdns": map[string]any{"ds": []any{map[string]any{"key_tag": 1, "alg": 13, "digest_type": 1, "digest": "AB"}}},
	})
	assert.ErrorIs(t, err, registrar.ErrUnsupported)
	assert.False(t, s.createDomainCalled)

	_, err = opTable["create_domain"](ctx, s, map[string]any{"name": "a.example"})
	require.NoError(t, err)
	assert.True(t, s.createDomainCalled)
}

func TestLoadScenarioRejectsUnsupportedConflicts(t *testing.T) {
	dir := t.TempDir()
	for name, exp := range map[string]string{
		"code":   "code: 1000",
		"codes":  "codes: [1000]",
		"fields": "fields: {a: b}",
	} {
		p := filepath.Join(dir, name+".yaml")
		y := "name: x\nsteps:\n  - name: s\n    op: secdns_domain\n    expect:\n      unsupported: true\n      " + exp + "\n"
		require.NoError(t, os.WriteFile(p, []byte(y), 0o600))
		_, err := LoadScenario(p)
		assert.Error(t, err, name)
	}
}
