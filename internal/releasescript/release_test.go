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

const versionGo = `package eppmock

const (
	// ReleaseVersion is the release.
	ReleaseVersion = "1.3.0"
	// ModuleVersion is the module version.
	ModuleVersion = "0.2.0"
)
`

type repo struct {
	dir string
	env []string
}

// cleanEnv drops git variables that could leak the real repository into the temp one.
func cleanEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_DIR=") || strings.HasPrefix(kv, "GIT_WORK_TREE=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func (r *repo) write(t *testing.T, rel, body string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(r.dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(body), mode))
}

func (r *repo) git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return string(out)
}

func (r *repo) commitAll(t *testing.T, msg string) {
	t.Helper()
	r.git(t, "add", "-A")
	r.git(t, "commit", "-q", "-m", msg)
}

func (r *repo) commitAndPush(t *testing.T, msg string) {
	t.Helper()
	r.commitAll(t, msg)
	r.git(t, "push", "-q", "origin", "main")
}

func linkTools(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p, err := exec.LookPath(n)
		if err != nil {
			continue
		}
		require.NoError(t, os.Symlink(p, filepath.Join(dir, n)))
	}
}

func newRepo(t *testing.T, extraTools ...string) *repo {
	t.Helper()
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	root := t.TempDir()
	fakeBin := filepath.Join(root, "fakebin")
	realBin := filepath.Join(root, "realbin")
	require.NoError(t, os.MkdirAll(fakeBin, 0o755))
	require.NoError(t, os.MkdirAll(realBin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(fakeBin, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	// gh and a real docker are deliberately unreachable; make is a shim.
	require.NoError(t, os.WriteFile(filepath.Join(fakeBin, "make"), []byte(makeShim), 0o755))
	linkTools(t, realBin, "bash", "sh", "git", "sed", "grep", "cat", "env", "sort", "tr", "head",
		"dirname", "basename", "mktemp", "uname", "awk", "cut", "tee", "wc", "ls", "rm", "mkdir", "readlink", "sleep")
	linkTools(t, realBin, extraTools...)

	home := filepath.Join(root, "home")
	require.NoError(t, os.MkdirAll(home, 0o755))
	env := append(cleanEnv(),
		"PATH="+fakeBin+":"+realBin,
		"HOME="+home,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"FAKE_LOG="+filepath.Join(root, "fake.log"),
	)

	origin := filepath.Join(root, "origin.git")
	work := filepath.Join(root, "work")
	require.NoError(t, os.MkdirAll(work, 0o755))
	r := &repo{dir: work, env: env}

	bare := exec.Command("git", "init", "-q", "--bare", "-b", "main", origin)
	bare.Env = env
	out, err := bare.CombinedOutput()
	require.NoError(t, err, string(out))

	r.git(t, "init", "-q", "-b", "main")
	r.git(t, "config", "commit.gpgsign", "false")
	r.git(t, "config", "tag.gpgsign", "false")
	// The remote looks like GitHub (for the release URL) but insteadOf routes it to the local bare repo.
	const ghURL = "https://github.com/riftcell/epp-test.git"
	r.git(t, "remote", "add", "origin", ghURL)
	r.git(t, "config", "url."+origin+".insteadOf", ghURL)

	script, err := os.ReadFile("../../scripts/release.sh")
	require.NoError(t, err)
	r.write(t, "scripts/release.sh", string(script), 0o755)
	for _, name := range []string{"release-info.sh", "dockerhub-overview.sh", "eppmock-tag-guard.sh"} {
		body, rerr := os.ReadFile("../../scripts/" + name)
		require.NoError(t, rerr)
		r.write(t, "scripts/"+name, string(body), 0o755)
	}
	r.write(t, "VERSION", "1.3.0\n", 0o644)
	r.write(t, "testcontainers/eppmock/version.go", versionGo, 0o644)
	r.write(t, "CHANGELOG.md", "# Changelog\n\n## v1.3.0 - 2026-12-14\n\n- release body line\n", 0o644)
	r.write(t, "docs/release-notes/v1.3.0.md", "# v1.3.0\n", 0o644)
	r.write(t, "testcontainers/eppmock/go.mod",
		"module github.com/riftcell/epp-test/testcontainers/eppmock\n\ngo 1.26\n\nrequire github.com/riftcell/epp-test v1.2.0\n", 0o644)
	r.commitAll(t, "initial")
	r.git(t, "push", "-q", "-u", "origin", "main")
	// The guard needs the required root tag on origin; push it without creating a local tag.
	r.git(t, "push", "-q", "origin", "HEAD:refs/tags/v1.2.0")
	return r
}

const makeShim = `#!/bin/sh
if [ "$1" = "-s" ] && [ "$2" = "print-image" ]; then
  echo riftcell/epp-mock
  exit 0
fi
echo "make $*" >> "$FAKE_LOG"
exit 0
`

const ghShim = `#!/bin/sh
echo "gh $*" >> "$FAKE_LOG"
case "$1 $2" in
  "run list")
    [ "${GH_LIST_EMPTY:-0}" = "1" ] || echo 4242
    ;;
  "run watch") exit "${GH_WATCH_EXIT:-0}" ;;
  "run view") echo https://github.com/riftcell/epp-test/actions/runs/4242/job/9 ;;
  "run cancel") exit "${GH_CANCEL_EXIT:-0}" ;;
esac
exit 0
`

// installGH puts a gh shim in front of PATH.
func (r *repo) installGH(t *testing.T) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ghbin")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(ghShim), 0o755))
	for i, kv := range r.env {
		if strings.HasPrefix(kv, "PATH=") {
			r.env[i] = "PATH=" + dir + ":" + strings.TrimPrefix(kv, "PATH=")
		}
	}
}

func (r *repo) setEnv(kv ...string) { r.env = append(r.env, kv...) }

func (r *repo) fakeLog(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(r.dir), "fake.log"))
	if err != nil {
		return ""
	}
	return string(b)
}

type result struct {
	stdout, stderr string
	code           int
}

func (r *repo) run(t *testing.T) result {
	t.Helper()
	return r.runArgs(t, "--dry-run", "1.3.0")
}

func (r *repo) runArgs(t *testing.T, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"scripts/release.sh"}, args...)...)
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

func requireOrdered(t *testing.T, out string, wants ...string) {
	t.Helper()
	prev := -1
	for _, w := range wants {
		i := strings.Index(out, w)
		require.GreaterOrEqual(t, i, 0, "missing %q in:\n%s", w, out)
		require.Greater(t, i, prev, "%q out of order in:\n%s", w, out)
		prev = i
	}
}

func TestLocalDryRunPrintsStepsInOrder(t *testing.T) {
	r := newRepo(t)
	res := r.runArgs(t, "--dry-run", "--local", "1.3.0")
	require.Equal(t, 0, res.code, res.stderr)
	requireOrdered(t, res.stdout,
		"git tag -a v1.3.0",
		"git push origin v1.3.0",
		"gh run cancel",
		"make docker-release VERSION=1.3.0",
		"make docker-push VERSION=1.3.0",
		"docker rmi riftcell/epp-mock:v1.3.0",
		"make test-testcontainers",
		"git tag -a testcontainers/eppmock/v0.2.0",
		"git push origin testcontainers/eppmock/v0.2.0",
		"github.com/riftcell/epp-test/releases/new?tag=v1.3.0",
		"scripts/dockerhub-overview.sh sync --repo riftcell/epp-mock",
		"dry run complete: nothing was changed",
	)
	assert.Contains(t, res.stdout, "gh run cancel (release.yml run for v1.3.0)")
	assert.Equal(t, "v1.2.0", strings.TrimSpace(r.git(t, "tag", "--list")), "dry run must not create tags beyond the fixture root tag")
}

func TestDryRunSkipsExistingRemoteTag(t *testing.T) {
	r := newRepo(t)
	r.git(t, "tag", "-a", "v1.3.0", "-m", "v1.3.0")
	r.git(t, "push", "-q", "origin", "v1.3.0")
	res := r.runArgs(t, "--dry-run", "--local", "1.3.0")
	require.Equal(t, 0, res.code, res.stderr)
	assert.NotContains(t, res.stdout, "git tag -a v1.3.0")
	assert.NotContains(t, res.stdout, "git push origin v1.3.0")
	assert.NotContains(t, res.stdout, "gh run cancel")
	assert.Contains(t, res.stdout, "skipped: v1.3.0 already on origin")
	assert.Contains(t, res.stdout, "git tag -a testcontainers/eppmock/v0.2.0")
}

func TestDefaultFlowDryRun(t *testing.T) {
	r := newRepo(t)
	res := r.run(t)
	require.Equal(t, 0, res.code, res.stderr)
	requireOrdered(t, res.stdout,
		"+ make test",
		"+ make lint",
		"+ make test-compat",
		"git tag -a v1.3.0",
		"git push origin v1.3.0",
		"+ gh run watch (release.yml run for v1.3.0)",
		"dry run complete",
	)
	for _, bad := range []string{"make docker-release", "make docker-push", "testcontainers/eppmock/v", "gh release create"} {
		assert.NotContains(t, res.stdout, bad)
	}
	assert.Equal(t, "v1.2.0", strings.TrimSpace(r.git(t, "tag", "--list")), "dry run must not create tags beyond the fixture root tag")
}

func TestRCAccepted(t *testing.T) {
	r := newRepo(t)
	r.write(t, "VERSION", "1.4.0\n", 0o644)
	r.write(t, "testcontainers/eppmock/version.go", strings.Replace(versionGo, `"1.3.0"`, `"1.4.0"`, 1), 0o644)
	r.write(t, "CHANGELOG.md", "# Changelog\n\n## Unreleased (v1.4.0)\n\n- body line\n", 0o644)
	r.commitAndPush(t, "rc fixture")

	res := r.runArgs(t, "--dry-run", "1.4.0-rc.1")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Contains(t, res.stdout, "git tag -a v1.4.0-rc.1")
	assert.NotContains(t, res.stdout, "testcontainers/eppmock/v")

	res = r.runArgs(t, "--dry-run", "--local", "1.4.0-rc.1")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "refuses pre-release")

	res = r.runArgs(t, "--dry-run", "1.4.0")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "unreleased")

	res = r.runArgs(t, "--dry-run", "1.5.0-rc.1")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "VERSION file")

	res = r.runArgs(t, "--dry-run", "1.4")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "must look like")
}

func TestRealFlowPushesTagAndWatches(t *testing.T) {
	r := newRepo(t)
	r.installGH(t)
	r.setEnv("RELEASE_RUN_WAIT=2", "RELEASE_POLL_INTERVAL=1")
	res := r.runArgs(t, "--yes", "1.3.0")
	require.Equal(t, 0, res.code, res.stderr+res.stdout)
	assert.NotEmpty(t, strings.TrimSpace(r.git(t, "ls-remote", "--tags", "origin", "v1.3.0")))
	log := r.fakeLog(t)
	for _, want := range []string{"make test", "make lint", "make test-compat", "gh run list", "gh run watch 4242 --exit-status"} {
		assert.Contains(t, log, want)
	}
	assert.Contains(t, res.stdout, "release v1.3.0 workflow finished")
}

func TestWatchFailureExitsNonZeroWithJobURL(t *testing.T) {
	r := newRepo(t)
	r.installGH(t)
	r.setEnv("RELEASE_RUN_WAIT=2", "RELEASE_POLL_INTERVAL=1", "GH_WATCH_EXIT=1")
	res := r.runArgs(t, "--yes", "1.3.0")
	assert.NotEqual(t, 0, res.code)
	out := res.stdout + res.stderr
	assert.Contains(t, out, "actions/runs/4242/job/9")
	assert.Contains(t, out, "FAILED")
}

func TestNoGhPrintsActionsURL(t *testing.T) {
	r := newRepo(t)
	res := r.runArgs(t, "--yes", "1.3.0")
	require.Equal(t, 0, res.code, res.stderr)
	assert.Contains(t, res.stdout, "https://github.com/riftcell/epp-test/actions/workflows/release.yml")
}

func TestRunNotFound(t *testing.T) {
	r := newRepo(t)
	r.installGH(t)
	r.setEnv("RELEASE_RUN_WAIT=1", "RELEASE_POLL_INTERVAL=1", "GH_LIST_EMPTY=1")
	res := r.runArgs(t, "--yes", "1.3.0")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "could not find the release.yml run")
}

func TestLocalCancelRightAfterTagPush(t *testing.T) {
	r := newRepo(t)
	res := r.runArgs(t, "--dry-run", "--local", "1.3.0")
	require.Equal(t, 0, res.code, res.stderr)
	requireOrdered(t, res.stdout,
		"git push origin v1.3.0",
		"gh run cancel (release.yml run for v1.3.0)",
		"make docker-release",
	)
}

func TestReleaseScriptHasNoHardcodedImage(t *testing.T) {
	body, err := os.ReadFile("../../scripts/release.sh")
	require.NoError(t, err)
	assert.NotContains(t, string(body), "riftcell/epp-mock")
}

func TestPreflightFailures(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, r *repo)
		want   string
	}{
		{"wrong branch", func(t *testing.T, r *repo) { r.git(t, "checkout", "-q", "-b", "feature") }, "branch main"},
		{"dirty tree", func(t *testing.T, r *repo) { r.write(t, "stray.txt", "x", 0o644) }, "not clean"},
		{"VERSION file mismatch", func(t *testing.T, r *repo) {
			r.write(t, "VERSION", "1.3.1\n", 0o644)
			r.commitAndPush(t, "bump")
		}, "VERSION file"},
		{"ReleaseVersion mismatch", func(t *testing.T, r *repo) {
			r.write(t, "testcontainers/eppmock/version.go", strings.Replace(versionGo, `"1.3.0"`, `"1.3.1"`, 1), 0o644)
			r.commitAndPush(t, "bump")
		}, "ReleaseVersion"},
		{"unreleased changelog", func(t *testing.T, r *repo) {
			r.write(t, "CHANGELOG.md", "## v1.3.0 - unreleased\n", 0o644)
			r.commitAndPush(t, "undate")
		}, "unreleased"},
		{"tag on another commit", func(t *testing.T, r *repo) {
			r.write(t, "extra.txt", "x", 0o644)
			r.commitAndPush(t, "second")
			r.git(t, "tag", "v1.3.0", "HEAD~1")
		}, "not HEAD"},
		{"main differs from origin", func(t *testing.T, r *repo) {
			r.write(t, "extra.txt", "x", 0o644)
			r.commitAll(t, "unpushed")
		}, "origin/main"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t)
			tc.mutate(t, r)
			res := r.run(t)
			assert.NotEqual(t, 0, res.code, "stdout: %s", res.stdout)
			assert.Contains(t, res.stderr, tc.want)
		})
	}
}
