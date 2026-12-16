//go:build unit

package releasescript_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func infoInstall(t *testing.T, r *repo) {
	t.Helper()
	script, err := os.ReadFile("../../scripts/release-info.sh")
	require.NoError(t, err)
	r.write(t, "scripts/release-info.sh", string(script), 0o755)
	// newRepo already installs and commits release-info.sh; commit only if it changed.
	if strings.TrimSpace(r.git(t, "status", "--porcelain")) != "" {
		r.commitAll(t, "install release-info")
	}
}

func infoRunEnv(t *testing.T, r *repo, env []string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"scripts/release-info.sh"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = env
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

func infoRun(t *testing.T, r *repo, args ...string) result {
	t.Helper()
	return infoRunEnv(t, r, r.env, args...)
}

// infoRC switches the fixture to 1.4.0 with the given CHANGELOG body.
func infoRC(t *testing.T, r *repo, changelog string) {
	t.Helper()
	r.write(t, "VERSION", "1.4.0\n", 0o644)
	r.write(t, "testcontainers/eppmock/version.go", strings.Replace(versionGo, `"1.3.0"`, `"1.4.0"`, 1), 0o644)
	r.write(t, "CHANGELOG.md", changelog, 0o644)
}

func infoNew(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	infoInstall(t, r)
	return r
}

const infoStableOut = "tag=v1.3.0\nversion=1.3.0\nbase=1.3.0\nis_rc=false\nmodule_version=0.2.0\nmodule_tag=testcontainers/eppmock/v0.2.0\n"

func TestInfoStableOutput(t *testing.T) {
	r := infoNew(t)
	for _, arg := range []string{"v1.3.0", "1.3.0"} {
		res := infoRun(t, r, arg)
		require.Equal(t, 0, res.code, res.stderr)
		assert.Equal(t, infoStableOut, res.stdout)
	}
}

func TestInfoRCOutput(t *testing.T) {
	r := infoNew(t)
	infoRC(t, r, "# Changelog\n\n## Unreleased (v1.4.0)\n\n- thing\n")
	res := infoRun(t, r, "v1.4.0-rc.1")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Equal(t, "tag=v1.4.0-rc.1\nversion=1.4.0-rc.1\nbase=1.4.0\nis_rc=true\nmodule_version=0.2.0\nmodule_tag=testcontainers/eppmock/v0.2.0\n", res.stdout)
}

func TestInfoStableRejectsUndated(t *testing.T) {
	r := infoNew(t)
	infoRC(t, r, "# Changelog\n\n## Unreleased (v1.4.0)\n\n- thing\n")
	res := infoRun(t, r, "v1.4.0")
	assert.Equal(t, 1, res.code)
	assert.Contains(t, res.stderr, "unreleased")
	assert.Empty(t, res.stdout)
}

func TestInfoRCAcceptsUndatedHeadings(t *testing.T) {
	for name, heading := range map[string]string{
		"plain": "## v1.4.0",
		"dated": "## v1.4.0 - 2026-12-20",
	} {
		t.Run(name, func(t *testing.T) {
			r := infoNew(t)
			infoRC(t, r, "# Changelog\n\n"+heading+"\n\n- thing\n")
			res := infoRun(t, r, "v1.4.0-rc.2")
			require.Equal(t, 0, res.code, res.stderr)
			assert.Contains(t, res.stdout, "is_rc=true")
		})
	}
}

func TestInfoRCWithoutSectionFails(t *testing.T) {
	r := infoNew(t)
	infoRC(t, r, "# Changelog\n\n## v1.3.0 - 2026-12-14\n")
	res := infoRun(t, r, "v1.4.0-rc.1")
	assert.Equal(t, 1, res.code)
	assert.Contains(t, res.stderr, "no section")
}

func TestInfoBadVersionTable(t *testing.T) {
	r := infoNew(t)
	for _, arg := range []string{"v1.4", "v1.4.0-rc", "v1.4.0-rc.x", "v1.4.0-beta.1", "vX", ""} {
		res := infoRun(t, r, arg)
		assert.Equal(t, 1, res.code, "arg %q", arg)
		assert.Contains(t, res.stderr, "must look like", "arg %q", arg)
		assert.Empty(t, res.stdout, "arg %q", arg)
	}
}

func TestInfoBaseMismatch(t *testing.T) {
	r := infoNew(t)
	infoRC(t, r, "# Changelog\n\n## Unreleased (v1.5.0)\n\n- thing\n")
	res := infoRun(t, r, "v1.5.0-rc.1")
	assert.Equal(t, 1, res.code)
	assert.Contains(t, res.stderr, "VERSION file")

	// VERSION matches, ReleaseVersion does not.
	r.write(t, "VERSION", "1.5.0\n", 0o644)
	res = infoRun(t, r, "v1.5.0-rc.1")
	assert.Equal(t, 1, res.code)
	assert.Contains(t, res.stderr, "ReleaseVersion")
}

func TestInfoNotesExtraction(t *testing.T) {
	r := infoNew(t)
	infoRC(t, r, "# Changelog\n\n## Unreleased (v1.4.0)\n\n### Added\n\n- shiny feature\n\n## v1.3.0 - 2026-12-14\n\n- old\n")
	out := filepath.Join(t.TempDir(), "notes.md")
	res := infoRun(t, r, "--notes-file", out, "v1.4.0-rc.1")
	require.Equal(t, 0, res.code, res.stderr)
	b, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Contains(t, string(b), "## Unreleased (v1.4.0)")
	assert.Contains(t, string(b), "- shiny feature")
	assert.NotContains(t, string(b), "## v1.3.0")
	assert.NotContains(t, string(b), "- old")
}

func TestInfoNotesStableDated(t *testing.T) {
	r := infoNew(t)
	r.write(t, "CHANGELOG.md", "# Changelog\n\n## Unreleased (v1.4.0)\n\n- next\n\n## v1.3.0 - 2026-12-14\n\n- released\n", 0o644)
	out := filepath.Join(t.TempDir(), "notes.md")
	res := infoRun(t, r, "--notes-file", out, "v1.3.0")
	require.Equal(t, 0, res.code, res.stderr)
	b, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Contains(t, string(b), "- released")
	assert.NotContains(t, string(b), "- next")
}

func TestInfoEmptyNotes(t *testing.T) {
	r := infoNew(t)
	infoRC(t, r, "# Changelog\n\n## Unreleased (v1.4.0)\n\n## v1.3.0 - 2026-12-14\n\n- old\n")
	out := filepath.Join(t.TempDir(), "notes.md")
	res := infoRun(t, r, "--notes-file", out, "v1.4.0-rc.1")
	assert.Equal(t, 1, res.code)
	assert.Contains(t, res.stderr, "empty")
}

func TestInfoGithubOutput(t *testing.T) {
	r := infoNew(t)
	gh := filepath.Join(t.TempDir(), "gh_output")
	require.NoError(t, os.WriteFile(gh, []byte("pre=1\n"), 0o644))
	env := append(append([]string{}, r.env...), "GITHUB_OUTPUT="+gh)
	res := infoRunEnv(t, r, env, "v1.3.0")
	require.Equal(t, 0, res.code, res.stderr)
	b, err := os.ReadFile(gh)
	require.NoError(t, err)
	assert.Equal(t, "pre=1\n"+infoStableOut, string(b))
}
