//go:build unit

package releasescript_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	gateOld = "2020-01-01T00:00:00Z"
	gateNew = "" // empty: use the current time
)

// gateRepo builds a repo whose main (local and origin) is old, with the gate script installed.
func gateRepo(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t, "date", "tail")
	body, err := os.ReadFile("../../scripts/nightly-gate.sh")
	require.NoError(t, err)
	r.write(t, "scripts/nightly-gate.sh", string(body), 0o755)
	r.gateGit(t, gateOld, "commit", "-q", "--amend", "--no-edit", "--date", gateOld)
	r.git(t, "push", "-q", "-f", "origin", "main")
	return r
}

// gateGit runs git with the author and committer date pinned (when date is non-empty).
func (r *repo) gateGit(t *testing.T, date string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	env := append([]string{}, r.env...)
	if date != "" {
		env = append(env, "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return string(out)
}

func (r *repo) gateTag(t *testing.T, date, name string) {
	t.Helper()
	r.gateGit(t, date, "tag", "-a", name, "-m", name)
}

func (r *repo) gateRun(t *testing.T, args ...string) (map[string]string, result) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{"scripts/nightly-gate.sh"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = r.env
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		require.True(t, errors.As(err, &ee), "run: %v", err)
		code = ee.ExitCode()
	}
	return gateParse(so.String()), result{so.String(), se.String(), code}
}

func gateParse(s string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			m[k] = v
		}
	}
	return m
}

func TestGateOldActivitySkips(t *testing.T) {
	r := gateRepo(t)
	r.gateTag(t, gateOld, "v1.3.0")
	got, res := r.gateRun(t, "--event", "schedule")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Equal(t, "false", got["run"])
	assert.Equal(t, "no activity in the last 7 days", got["reason"])
	assert.Equal(t, "v1.3.0", got["tag"])
}

func TestGateRecentCommitRuns(t *testing.T) {
	r := gateRepo(t)
	r.gateTag(t, gateOld, "v1.3.0")
	r.write(t, "new.txt", "x\n", 0o644)
	r.git(t, "add", "new.txt")
	r.gateGit(t, gateNew, "commit", "-q", "-m", "recent")
	r.git(t, "push", "-q", "origin", "main")
	got, res := r.gateRun(t, "--event", "schedule")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Equal(t, "true", got["run"])
	assert.Equal(t, "schedule", got["reason"])
}

func TestGateRecentTagOnlyRuns(t *testing.T) {
	r := gateRepo(t)
	r.gateTag(t, gateNew, "v1.3.0")
	got, res := r.gateRun(t, "--event", "schedule")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Equal(t, "true", got["run"])
	assert.Equal(t, "v1.3.0", got["tag"])
}

func TestGateDispatchAndWorkflowRunIgnoreActivity(t *testing.T) {
	r := gateRepo(t)
	r.gateTag(t, gateOld, "v1.3.0")
	for _, ev := range []string{"workflow_dispatch", "workflow_run"} {
		got, res := r.gateRun(t, "--event", ev)
		require.Equal(t, 0, res.code, res.stderr)
		assert.Equal(t, "true", got["run"], ev)
		assert.Equal(t, ev, got["reason"])
	}
}

func TestGateVersionSortAndIgnoredTags(t *testing.T) {
	r := gateRepo(t)
	for _, name := range []string{"v1.9.0", "v1.10.0", "v1.11.0-rc.1", "testcontainers/eppmock/v0.3.0", "v2.0.0-rc.1"} {
		r.gateTag(t, gateOld, name)
	}
	got, res := r.gateRun(t, "--event", "workflow_dispatch")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Equal(t, "v1.10.0", got["tag"])
}

func TestGateNoStableTag(t *testing.T) {
	r := gateRepo(t)
	r.gateTag(t, gateNew, "v1.4.0-rc.1")
	r.gateTag(t, gateNew, "testcontainers/eppmock/v0.3.0")
	got, res := r.gateRun(t, "--event", "workflow_dispatch")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Equal(t, "false", got["run"])
	assert.Equal(t, "no stable tag", got["reason"])
	assert.Empty(t, got["tag"])
}

func TestGateWritesGithubOutput(t *testing.T) {
	r := gateRepo(t)
	r.gateTag(t, gateOld, "v1.3.0")
	out := filepath.Join(t.TempDir(), "gh_output")
	r.setEnv("GITHUB_OUTPUT=" + out)
	_, res := r.gateRun(t, "--event", "workflow_dispatch")
	require.Equal(t, 0, res.code, res.stderr)
	b, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Equal(t, "run=true\nreason=workflow_dispatch\ntag=v1.3.0\n", string(b))
}

func TestGateBadEvent(t *testing.T) {
	r := gateRepo(t)
	_, res := r.gateRun(t, "--event", "push")
	assert.Equal(t, 2, res.code)
	_, res = r.gateRun(t)
	assert.Equal(t, 2, res.code)
}
