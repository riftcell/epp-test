//go:build unit

package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordT captures Errorf so failing-step paths can be asserted.
type recordT struct {
	testing.TB
	errs []string
}

func (r *recordT) Errorf(f string, a ...any) { r.errs = append(r.errs, fmt.Sprintf(f, a...)) }

func writeClockScenario(t *testing.T, params string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.yaml")
	body := "name: clk\ncovers: [a.b.c, d.e.f]\nsteps:\n  - name: jump\n    op: advance_clock\n" + params +
		"  - name: after\n    op: check_domain\n    params:\n      names: [x.example]\n"
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

func TestAdvanceClock(t *testing.T) {
	t.Run("hook called with +30d", func(t *testing.T) {
		Flush()
		p := writeClockScenario(t, "    params:\n      by: \"+30d\"\n")
		var got []string
		RunScenarioWithOptions(t, p, &stubRegistrar{}, Options{Clock: func(_ context.Context, s string) error {
			got = append(got, s)
			return nil
		}})
		assert.Equal(t, []string{"+30d"}, got)
		res := Flush()
		require.Len(t, res, 1)
		assert.Equal(t, "advance_clock", res[0].Steps[0].Op)
		assert.True(t, res[0].Steps[0].Passed)
	})
	t.Run("nil hook fails", func(t *testing.T) {
		Flush()
		p := writeClockScenario(t, "    params:\n      by: \"+30d\"\n")
		rt := &recordT{TB: t}
		RunScenarioWithOptions(rt, p, &stubRegistrar{}, Options{})
		require.Len(t, rt.errs, 1)
		assert.Contains(t, rt.errs[0], "advance_clock needs Options.Clock")
		res := Flush()
		require.Len(t, res, 1)
		assert.Len(t, res[0].Steps, 1, "later steps must not run")
	})
	t.Run("empty by", func(t *testing.T) {
		Flush()
		p := writeClockScenario(t, "")
		rt := &recordT{TB: t}
		RunScenarioWithOptions(rt, p, &stubRegistrar{}, Options{Clock: func(context.Context, string) error { return nil }})
		require.Len(t, rt.errs, 1)
		assert.Contains(t, rt.errs[0], "advance_clock: params.by is required")
		Flush()
	})
	t.Run("hook error", func(t *testing.T) {
		Flush()
		p := writeClockScenario(t, "    params:\n      by: \"+1y\"\n")
		rt := &recordT{TB: t}
		RunScenarioWithOptions(rt, p, &stubRegistrar{}, Options{Clock: func(context.Context, string) error { return errors.New("boom") }})
		require.Len(t, rt.errs, 1)
		assert.Contains(t, rt.errs[0], "boom")
		res := Flush()
		require.Len(t, res, 1)
		assert.Len(t, res[0].Steps, 1)
	})
	t.Run("Covers loading", func(t *testing.T) {
		p := writeClockScenario(t, "    params:\n      by: \"+1d\"\n")
		s, err := LoadScenario(p)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.b.c", "d.e.f"}, s.Covers)

		s, err = LoadScenario(writeCreateScenario(t))
		require.NoError(t, err)
		assert.Nil(t, s.Covers)
	})
}
