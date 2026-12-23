//go:build unit

package releasescript_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const guardRoot = "github.com/riftcell/epp-test"

func guardGoMod(body string) string {
	return "module " + guardRoot + "/testcontainers/eppmock\n\ngo 1.26\n\n" + body
}

func runTagGuard(t *testing.T, r *repo, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"scripts/eppmock-tag-guard.sh"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = r.env
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		require.True(t, errors.As(err, &ee), "run: %v", err)
		code = ee.ExitCode()
	}
	return result{so.String(), se.String(), code}
}

func TestEppmockTagGuard(t *testing.T) {
	script, err := os.ReadFile("../../scripts/eppmock-tag-guard.sh")
	require.NoError(t, err)

	cases := []struct {
		name       string
		gomod      string // empty: no go.mod
		originTag  string // tag pushed to origin, empty for none
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "single-line replace",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.0\n\nreplace " + guardRoot + " => ../..\n"),
			originTag:  "v1.5.0",
			wantCode:   10,
			wantStderr: "replace",
		},
		{
			name:       "block replace",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.0\n\nreplace (\n\tgithub.com/other/x => ../x\n\t" + guardRoot + " => ../..\n)\n"),
			originTag:  "v1.5.0",
			wantCode:   10,
			wantStderr: "replace",
		},
		{
			name:       "own module path and comments are not a replace",
			gomod:      guardGoMod("// replace " + guardRoot + " => ../.. was removed\nrequire (\n\t" + guardRoot + " v1.5.0\n)\n"),
			originTag:  "v1.5.0",
			wantCode:   0,
			wantStdout: "ok (requires v1.5.0)",
		},
		{
			name:       "rc require",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.0-rc.1\n"),
			originTag:  "v1.5.0-rc.1",
			wantCode:   1,
			wantStderr: "pre-release",
		},
		{
			name:       "pseudo-version require",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.1-0.20260101000000-abcdef123456\n"),
			wantCode:   1,
			wantStderr: "pseudo-version",
		},
		{
			name:       "tag absent on origin",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.0\n"),
			wantCode:   1,
			wantStderr: "not on origin",
		},
		{
			name:       "tag absent with --soft",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.0\n"),
			args:       []string{"--soft"},
			wantCode:   0,
			wantStdout: "warn",
		},
		{
			name:       "ok",
			gomod:      guardGoMod("require " + guardRoot + " v1.5.0\n"),
			originTag:  "v1.5.0",
			wantCode:   0,
			wantStdout: "ok (requires v1.5.0)",
		},
		{
			name:       "no root require",
			gomod:      guardGoMod("require github.com/other/x v1.0.0\n"),
			wantCode:   1,
			wantStderr: "no require",
		},
		{
			name:       "missing go.mod",
			wantCode:   1,
			wantStderr: "not found",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t)
			r.write(t, "scripts/eppmock-tag-guard.sh", string(script), 0o755)
			if tc.gomod != "" {
				r.write(t, "testcontainers/eppmock/go.mod", tc.gomod, 0o644)
			} else {
				require.NoError(t, os.Remove(filepath.Join(r.dir, "testcontainers/eppmock/go.mod")))
			}
			r.commitAndPush(t, "fixture")
			if tc.originTag != "" {
				r.git(t, "push", "-q", "origin", "HEAD:refs/tags/"+tc.originTag)
			}
			res := runTagGuard(t, r, tc.args...)
			require.Equal(t, tc.wantCode, res.code, "stdout=%s stderr=%s", res.stdout, res.stderr)
			if tc.wantStdout != "" {
				assert.Contains(t, res.stdout, tc.wantStdout)
			}
			if tc.wantStderr != "" {
				assert.Contains(t, res.stderr, tc.wantStderr)
			}
		})
	}
}
