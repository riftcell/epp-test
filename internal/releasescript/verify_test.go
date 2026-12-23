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
	verifyDigest = "sha256:aaaa"
	verifyOther  = "sha256:bbbb"
	verifyBoth   = `{"manifests":[{"platform":{"os":"linux","architecture":"amd64"}},{"platform":{"os":"linux","architecture":"arm64"}}]}`
	verifyAmd    = `{"manifests":[{"platform":{"os":"linux","architecture":"amd64"}}]}`
)

const stubDocker = `#!/bin/sh
case "$*" in
  *"imagetools inspect --raw"*) printf '%s' "$STUB_RAW" ;;
  *"imagetools inspect"*":latest"*) echo "$STUB_LATEST" ;;
  *"imagetools inspect"*) echo "$STUB_DIGEST" ;;
  run*) echo "mock-epp-server $STUB_VERSION" ;;
  *) echo "unexpected docker $*" >&2; exit 1 ;;
esac
`

const stubGh = `#!/bin/sh
jq -n --arg body "$STUB_BODY" --arg tag "v$STUB_VERSION" --argjson pre "$STUB_PRE" '{body:$body,isPrerelease:$pre,tagName:$tag}'
`

const stubGit = `#!/bin/sh
printf '%s' "$STUB_LSREMOTE"
`

const stubGo = `#!/bin/sh
echo "go $*" >>"$STUB_LOG"
if [ "$1" = build ] && [ -n "$STUB_BUILD_FAIL" ]; then
  echo "build exploded" >&2
  exit 1
fi
exit 0
`

const stubInfo = `#!/bin/sh
notes=""
while [ $# -gt 0 ]; do
  case "$1" in
    --notes-file) notes=$2; shift 2 ;;
    *) shift ;;
  esac
done
[ -z "$notes" ] || printf '## v1.4.0\n\nnotes body\n' >"$notes"
echo "module_version=0.3.0"
echo "module_tag=testcontainers/eppmock/v0.3.0"
`

const stubOverview = `#!/bin/sh
echo "overview $*" >>"$STUB_LOG"
exit 0
`

type verifyEnv struct {
	dir  string
	env  []string
	args []string
}

func newVerifyEnv(t *testing.T, version string) *verifyEnv {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	dir := t.TempDir()
	body, err := os.ReadFile("../../scripts/verify-release.sh")
	require.NoError(t, err)
	put := func(rel, content string) string {
		p := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o755))
		return p
	}
	put("scripts/verify-release.sh", string(body))
	put("scripts/release-info.sh", stubInfo)
	put("scripts/dockerhub-overview.sh", stubOverview)
	rc := strings.Contains(version, "-rc.")
	pre := "false"
	latest := verifyDigest
	if rc {
		pre = "true"
		latest = verifyOther
	}
	env := append(cleanEnv(),
		"DOCKER="+put("bin/docker", stubDocker),
		"GH="+put("bin/gh", stubGh),
		"GO="+put("bin/go", stubGo),
		"GIT="+put("bin/git", stubGit),
		"IMAGE=example/epp-mock",
		"VERIFY_SLEEP=0",
		"STUB_VERSION="+version,
		"STUB_DIGEST="+verifyDigest,
		"STUB_LATEST="+latest,
		"STUB_RAW="+verifyBoth,
		"STUB_BODY=## v1.4.0\n\nnotes body\n",
		"STUB_PRE="+pre,
		"STUB_LSREMOTE=",
		"STUB_BUILD_FAIL=",
		"STUB_LOG="+filepath.Join(dir, "stub.log"),
	)
	return &verifyEnv{dir: dir, env: env, args: []string{"scripts/verify-release.sh", version}}
}

func (v *verifyEnv) set(kv string) { v.env = append(v.env, kv) }

func (v *verifyEnv) run(t *testing.T) result {
	t.Helper()
	cmd := exec.Command("bash", v.args...)
	cmd.Dir = v.dir
	cmd.Env = v.env
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		require.True(t, errors.As(err, &ee), "run: %v", err)
		code = ee.ExitCode()
	}
	return result{so.String(), se.String(), code}
}

func TestVerifyStableOK(t *testing.T) {
	v := newVerifyEnv(t, "1.4.0")
	res := v.run(t)
	require.Equal(t, 0, res.code, res.stderr)
	for _, name := range []string{"dockerhub-tag", "platforms", "latest-digest", "module-proxy", "github-release", "overview"} {
		assert.Contains(t, res.stdout, "PASS "+name)
	}
	assert.Contains(t, res.stdout, "all checks passed")
	logb, err := os.ReadFile(filepath.Join(v.dir, "stub.log"))
	require.NoError(t, err)
	assert.Contains(t, string(logb), "readback --strict --repo example/epp-mock")
}

func TestVerifyModuleBuildProbe(t *testing.T) {
	t.Run("build runs by default", func(t *testing.T) {
		v := newVerifyEnv(t, "1.4.0")
		res := v.run(t)
		require.Equal(t, 0, res.code, res.stderr)
		logb, err := os.ReadFile(filepath.Join(v.dir, "stub.log"))
		require.NoError(t, err)
		assert.Contains(t, string(logb), "go build ./...")
	})
	t.Run("build failure fails module-proxy", func(t *testing.T) {
		v := newVerifyEnv(t, "1.4.0")
		v.set("STUB_BUILD_FAIL=1")
		res := v.run(t)
		assert.NotEqual(t, 0, res.code)
		assert.Contains(t, res.stderr, "FAIL module-proxy")
		assert.Contains(t, res.stderr, "build exploded")
	})
	t.Run("skip-module skips the check and the build", func(t *testing.T) {
		v := newVerifyEnv(t, "1.4.0")
		v.set("STUB_BUILD_FAIL=1")
		v.args = []string{"scripts/verify-release.sh", "--skip-module", "1.4.0"}
		res := v.run(t)
		require.Equal(t, 0, res.code, res.stderr)
		assert.Contains(t, res.stdout, "SKIP module-proxy")
		assert.NotContains(t, res.stdout, "PASS module-proxy")
		logb, err := os.ReadFile(filepath.Join(v.dir, "stub.log"))
		require.NoError(t, err)
		assert.NotContains(t, string(logb), "go build")
	})
}

func TestVerifyLatestMismatch(t *testing.T) {
	v := newVerifyEnv(t, "1.4.0")
	v.set("STUB_LATEST=" + verifyOther)
	res := v.run(t)
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "latest")
}

func TestVerifyMissingArm64(t *testing.T) {
	v := newVerifyEnv(t, "1.4.0")
	v.set("STUB_RAW=" + verifyAmd)
	res := v.run(t)
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "linux/arm64")
}

func TestVerifyNotesMismatch(t *testing.T) {
	v := newVerifyEnv(t, "1.4.0")
	v.set("STUB_BODY=something else\n")
	res := v.run(t)
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "release notes")
}

func TestVerifyNotesTrailingWhitespaceIgnored(t *testing.T) {
	v := newVerifyEnv(t, "1.4.0")
	v.set("STUB_BODY=## v1.4.0\n\nnotes body\n\n\n")
	res := v.run(t)
	require.Equal(t, 0, res.code, res.stderr)
}

func TestVerifyRCOK(t *testing.T) {
	v := newVerifyEnv(t, "1.4.0-rc.1")
	res := v.run(t)
	require.Equal(t, 0, res.code, res.stderr)
	assert.Contains(t, res.stdout, "PASS module-tag-absent")
	assert.NotContains(t, res.stdout, "module-proxy")
	assert.NotContains(t, res.stdout, "PASS overview")
}

func TestVerifyRCFailures(t *testing.T) {
	t.Run("not prerelease", func(t *testing.T) {
		v := newVerifyEnv(t, "1.4.0-rc.1")
		v.set("STUB_PRE=false")
		res := v.run(t)
		assert.NotEqual(t, 0, res.code)
		assert.Contains(t, res.stderr, "prerelease")
	})
	t.Run("module tag exists", func(t *testing.T) {
		v := newVerifyEnv(t, "1.4.0-rc.1")
		v.set("STUB_LSREMOTE=abc\trefs/tags/testcontainers/eppmock/v0.3.0")
		res := v.run(t)
		assert.NotEqual(t, 0, res.code)
		assert.Contains(t, res.stderr, "testcontainers/eppmock/v0.3.0")
	})
	t.Run("latest moved to rc", func(t *testing.T) {
		v := newVerifyEnv(t, "1.4.0-rc.1")
		v.set("STUB_LATEST=" + verifyDigest)
		res := v.run(t)
		assert.NotEqual(t, 0, res.code)
		assert.Contains(t, res.stderr, "latest")
	})
}

func TestVerifyBadUsage(t *testing.T) {
	for _, arg := range []string{"", "banana", "1.4", "1.4.0-beta.1"} {
		v := newVerifyEnv(t, "1.4.0")
		v.args = []string{"scripts/verify-release.sh"}
		if arg != "" {
			v.args = append(v.args, arg)
		}
		res := v.run(t)
		assert.Equal(t, 2, res.code, "arg %q", arg)
		assert.Contains(t, res.stderr, "usage")
	}
}
