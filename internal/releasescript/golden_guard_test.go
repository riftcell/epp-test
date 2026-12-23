//go:build unit

package releasescript_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const guardGolden = "a/testdata/compat/v1.4.0-x.golden"

func guardGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func guardWrite(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
}

func guardCommit(t *testing.T, dir, msg string, paths ...string) {
	t.Helper()
	guardGit(t, dir, append([]string{"add", "-A", "--"}, paths...)...)
	guardGit(t, dir, "commit", "-q", "-m", msg)
}

func guardRepo(t *testing.T, tag bool) string {
	t.Helper()
	dir := t.TempDir()
	guardGit(t, dir, "init", "-q")
	guardWrite(t, dir, "README", "x\n")
	guardCommit(t, dir, "base", ".")
	if tag {
		guardGit(t, dir, "tag", "v1.4.0")
	}
	return dir
}

func runGuard(t *testing.T, dir string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("../../scripts/check-golden-v14.sh")
	require.NoError(t, err)
	cmd := exec.Command("bash", script)
	cmd.Env = append(os.Environ(), "GUARD_REPO="+dir, "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestGoldenGuardV14(t *testing.T) {
	t.Run("pass unchanged", func(t *testing.T) {
		dir := guardRepo(t, true)
		guardWrite(t, dir, guardGolden, "one\n")
		guardCommit(t, dir, "add golden", ".")
		out, err := runGuard(t, dir)
		require.NoError(t, err, out)
		require.Contains(t, out, "check-golden-v14: OK (1 files)")
	})

	t.Run("edited golden fails", func(t *testing.T) {
		dir := guardRepo(t, true)
		guardWrite(t, dir, guardGolden, "one\n")
		guardCommit(t, dir, "add golden", ".")
		guardWrite(t, dir, guardGolden, "two\n")
		guardCommit(t, dir, "edit golden", ".")
		out, err := runGuard(t, dir)
		require.Error(t, err)
		require.Contains(t, out, "never regenerate")
	})

	t.Run("no goldens fails", func(t *testing.T) {
		dir := guardRepo(t, true)
		out, err := runGuard(t, dir)
		require.Error(t, err)
		require.Contains(t, out, "no v1.4.0 goldens found")
	})

	t.Run("missing tag fails", func(t *testing.T) {
		dir := guardRepo(t, false)
		guardWrite(t, dir, guardGolden, "one\n")
		guardCommit(t, dir, "add golden", ".")
		out, err := runGuard(t, dir)
		require.Error(t, err)
		require.Contains(t, out, "git fetch --tags")
	})

	t.Run("deleted golden fails", func(t *testing.T) {
		dir := guardRepo(t, true)
		guardWrite(t, dir, guardGolden, "one\n")
		guardWrite(t, dir, "a/testdata/compat/v1.4.0-y.golden", "y\n")
		guardCommit(t, dir, "add goldens", ".")
		guardGit(t, dir, "rm", "-q", "--", guardGolden)
		guardGit(t, dir, "commit", "-q", "-m", "delete golden")
		out, err := runGuard(t, dir)
		require.Error(t, err)
		require.Contains(t, out, "deleted golden")
	})
}
