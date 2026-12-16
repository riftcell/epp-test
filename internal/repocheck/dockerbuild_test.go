// Package repocheck holds offline repository-hygiene tests that read build files
// (Makefile, CI workflows, scripts, Dockerfile) and fail on regressions.
package repocheck

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	dockerBuildRe = regexp.MustCompile(`docker\s+(buildx\s+)?build\b`)
	fromRe        = regexp.MustCompile(`(?i)^FROM\s+\S+(\s+AS\s+(\S+))?`)
)

// repoRoot walks up from this file's directory until it finds go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "go.mod not found above %s", file)
		dir = parent
	}
}

// scanDockerBuilds returns logical lines (backslash continuations joined) that
// run docker build / docker buildx build without an explicit --target.
// Comment lines are skipped.
func scanDockerBuilds(text string) []string {
	var offenders []string
	var cur strings.Builder
	flush := func() {
		line := cur.String()
		cur.Reset()
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			return
		}
		if dockerBuildRe.MatchString(line) && !strings.Contains(line, "--target") {
			offenders = append(offenders, strings.TrimSpace(line))
		}
	}
	for _, l := range strings.Split(text, "\n") {
		if strings.HasSuffix(l, "\\") {
			cur.WriteString(strings.TrimSuffix(l, "\\"))
			cur.WriteString(" ")
			continue
		}
		cur.WriteString(l)
		flush()
	}
	if cur.Len() > 0 {
		flush()
	}
	return offenders
}

func TestScanDockerBuildsSelfCheck(t *testing.T) {
	assert.NotEmpty(t, scanDockerBuilds("\tdocker build -t x ."))
	assert.NotEmpty(t, scanDockerBuilds("docker buildx build \\\n  -t x ."))
	assert.Empty(t, scanDockerBuilds("docker build --target t -t x ."))
	assert.Empty(t, scanDockerBuilds("docker build \\\n  --target t \\\n  -t x ."))
	assert.Empty(t, scanDockerBuilds("# docker build -t x ."))
}

func TestDockerBuildsHaveExplicitTarget(t *testing.T) {
	root := repoRoot(t)
	files := []string{filepath.Join(root, "Makefile")}
	for _, pat := range []string{".github/workflows/*.yml", ".github/workflows/*.yaml", "scripts/*"} {
		m, err := filepath.Glob(filepath.Join(root, pat))
		require.NoError(t, err)
		files = append(files, m...)
	}
	for _, f := range files {
		fi, err := os.Stat(f)
		require.NoError(t, err)
		if !fi.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		assert.Empty(t, scanDockerBuilds(string(b)), "%s: docker build without --target", f)
	}
}

func TestDockerfileStageOrder(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "Dockerfile"))
	require.NoError(t, err)
	var stages []string
	for _, l := range strings.Split(string(b), "\n") {
		if m := fromRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			stages = append(stages, m[2])
		}
	}
	require.NotEmpty(t, stages)
	assert.Equal(t, "mock-servers", stages[len(stages)-1], "last stage is the default target")
	assert.Contains(t, stages, "conformance")
}
