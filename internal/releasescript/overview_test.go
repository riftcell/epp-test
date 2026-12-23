//go:build unit

package releasescript_test

import (
	"encoding/json"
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
	ovToken  = "s3cret-pat"
	ovMarker = "<!-- Paste into Docker Hub > ns/name > Overview -->"
)

const ovCurlShim = `#!/bin/sh
out=""
url=""
method=""
stdin=0
prev=""
for a in "$@"; do
  case "$prev" in
    -o) out=$a ;;
    -X) method=$a ;;
  esac
  [ "$a" = "@-" ] && stdin=1
  url=$a
  prev=$a
done
echo "$*" >> "$OV_LOG"
n=$(wc -l < "$OV_LOG" | tr -d ' ')
if [ "$stdin" = 1 ]; then cat > "$OV_LOG.stdin.$n"; fi
case "$url" in
  */v2/auth/token) name=${method}_auth ;;
  *) name=${method}_repo ;;
esac
code=200
[ -f "$OV_RESP_DIR/$name.code" ] && code=$(cat "$OV_RESP_DIR/$name.code")
if [ -f "$OV_RESP_DIR/$name" ]; then cat "$OV_RESP_DIR/$name" > "$out"; else echo '{}' > "$out"; fi
printf '%s' "$code"
`

type ovEnv struct {
	dir     string
	respDir string
	log     string
	file    string
	env     []string
}

func ovSetup(t *testing.T, doc string) *ovEnv {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "fakebin")
	realBin := filepath.Join(dir, "realbin")
	require.NoError(t, os.MkdirAll(fake, 0o755))
	require.NoError(t, os.MkdirAll(realBin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(fake, "curl"), []byte(ovCurlShim), 0o755))
	for _, tool := range []string{"bash", "sh", "jq", "diff", "sed", "grep", "cat", "tr", "head", "tail", "wc", "mktemp", "rm", "chmod", "awk", "env", "make"} {
		if p, err := exec.LookPath(tool); err == nil {
			require.NoError(t, os.Symlink(p, filepath.Join(realBin, tool)))
		}
	}
	e := &ovEnv{dir: dir, respDir: filepath.Join(dir, "resp"), log: filepath.Join(dir, "curl.log"), file: filepath.Join(dir, "dockerhub.md")}
	require.NoError(t, os.MkdirAll(e.respDir, 0o755))
	require.NoError(t, os.WriteFile(e.log, nil, 0o644))
	require.NoError(t, os.WriteFile(e.file, []byte(doc), 0o644))
	e.env = []string{
		"PATH=" + fake + ":" + realBin,
		"HOME=" + dir,
		"OV_LOG=" + e.log,
		"OV_RESP_DIR=" + e.respDir,
		"DOCKERHUB_API=http://hub.invalid",
	}
	e.resp(t, "POST_auth", `{"access_token":"jwt"}`, "")
	return e
}

func (e *ovEnv) resp(t *testing.T, name, body, code string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(e.respDir, name), []byte(body), 0o644))
	if code != "" {
		require.NoError(t, os.WriteFile(filepath.Join(e.respDir, name+".code"), []byte(code), 0o644))
	}
}

func (e *ovEnv) remote(t *testing.T, text string) {
	t.Helper()
	b, err := json.Marshal(map[string]string{"full_description": text})
	require.NoError(t, err)
	e.resp(t, "GET_repo", string(b), "")
}

func (e *ovEnv) run(t *testing.T, creds bool, args ...string) (string, string, int) {
	t.Helper()
	script, err := filepath.Abs("../../scripts/dockerhub-overview.sh")
	require.NoError(t, err)
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = e.dir
	cmd.Env = append([]string{}, e.env...)
	if creds {
		cmd.Env = append(cmd.Env, "DOCKERHUB_USERNAME=user", "DOCKERHUB_TOKEN="+ovToken)
	}
	var so, se strings.Builder
	cmd.Stdout, cmd.Stderr = &so, &se
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		require.True(t, errors.As(err, &ee), "run: %v", err)
		code = ee.ExitCode()
	}
	return so.String(), se.String(), code
}

func (e *ovEnv) calls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(e.log)
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func ovDoc(body string) string { return ovMarker + "\n" + body }

func TestOverviewCheckRealFile(t *testing.T) {
	e := ovSetup(t, ovDoc("x\n"))
	docPath, err := filepath.Abs("../../docs/dockerhub.md")
	require.NoError(t, err)
	out, errOut, code := e.run(t, false, "check", "--repo", "ns/name", "--file", docPath)
	assert.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "overview OK:")
	assert.Contains(t, out, "max 24000")
}

func TestOverviewCheckMarkerMissing(t *testing.T) {
	e := ovSetup(t, "# no marker\nbody\n")
	_, errOut, code := e.run(t, false, "check", "--repo", "ns/name", "--file", e.file)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "marker")
}

func TestOverviewCheckSizeTooLarge(t *testing.T) {
	e := ovSetup(t, ovDoc(strings.Repeat("a", 24001)+"\n"))
	_, errOut, code := e.run(t, false, "check", "--repo", "ns/name", "--file", e.file)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "too large")

	e2 := ovSetup(t, ovDoc(strings.Repeat("a", 24000)+"\n"))
	_, errOut, code = e2.run(t, false, "check", "--repo", "ns/name", "--file", e2.file)
	assert.Equal(t, 0, code, errOut)
}

func TestOverviewBadUsageAndRepo(t *testing.T) {
	e := ovSetup(t, ovDoc("x\n"))
	_, _, code := e.run(t, false, "bogus")
	assert.Equal(t, 2, code)
	_, errOut, code := e.run(t, false, "check", "--repo", "Bad Repo", "--file", e.file)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "NS/NAME")
}

func TestOverviewSyncWritesAndReadsBack(t *testing.T) {
	e := ovSetup(t, ovDoc("hello\r\nworld\n\n"))
	e.remote(t, "old")
	e.resp(t, "PATCH_repo", `{}`, "")
	// Stateful shim: a PATCH flips the canned GET response to the new text.
	shim := strings.Replace(ovCurlShim, "n=$(wc", "if [ \"$method\" = PATCH ]; then cat \"$OV_RESP_DIR/GET_after\" > \"$OV_RESP_DIR/GET_repo\"; fi\nn=$(wc", 1)
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "fakebin", "curl"), []byte(shim), 0o755))
	b, _ := json.Marshal(map[string]string{"full_description": "hello\nworld"})
	e.resp(t, "GET_after", string(b), "")

	out, errOut, code := e.run(t, true, "sync", "--repo", "ns/name", "--file", e.file)
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "overview synced and read back")

	calls := e.calls(t)
	require.Len(t, calls, 4, strings.Join(calls, "\n"))
	assert.Contains(t, calls[0], "POST")
	assert.Contains(t, calls[0], "/v2/auth/token")
	assert.Contains(t, calls[1], "GET")
	assert.Contains(t, calls[2], "PATCH")
	assert.Contains(t, calls[2], "/v2/repositories/ns/name/")
	assert.Contains(t, calls[3], "GET")
	for _, c := range calls {
		assert.NotContains(t, c, ovToken)
	}
	raw, err := os.ReadFile(e.log + ".stdin.3")
	require.NoError(t, err)
	var got map[string]string
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "hello\nworld", got["full_description"])
	assert.NotContains(t, got["full_description"], "Paste")
	auth, err := os.ReadFile(e.log + ".stdin.1")
	require.NoError(t, err)
	assert.Contains(t, string(auth), ovToken, "PAT travels on stdin only")
}

func TestOverviewSyncAlreadyUpToDate(t *testing.T) {
	e := ovSetup(t, ovDoc("same text\n\n"))
	e.remote(t, "same text\r\n\n")
	out, errOut, code := e.run(t, true, "sync", "--repo", "ns/name", "--file", e.file)
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "already up to date")
	for _, c := range e.calls(t) {
		assert.NotContains(t, c, "PATCH")
	}
}

func TestOverviewSyncReadbackMismatch(t *testing.T) {
	e := ovSetup(t, ovDoc("new\n"))
	e.remote(t, "old")
	_, errOut, code := e.run(t, true, "sync", "--repo", "ns/name", "--file", e.file)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "read-back mismatch")
}

func TestOverviewSyncNeedsCredentials(t *testing.T) {
	e := ovSetup(t, ovDoc("new\n"))
	_, errOut, code := e.run(t, false, "sync", "--repo", "ns/name", "--file", e.file)
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "DOCKERHUB_USERNAME")
}

func TestOverviewReadbackReportsOnly(t *testing.T) {
	e := ovSetup(t, ovDoc("new\n"))
	e.remote(t, "old")
	out, errOut, code := e.run(t, true, "readback", "--repo", "ns/name", "--file", e.file)
	assert.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "differs")
	assert.Contains(t, out, "-old")
	assert.Contains(t, out, "+new")
	for _, c := range e.calls(t) {
		assert.NotContains(t, c, "PATCH")
	}

	_, _, code = e.run(t, true, "readback", "--repo", "ns/name", "--file", e.file, "--strict")
	assert.Equal(t, 1, code)
}

func TestOverviewReadbackNoCredentialsSkipsAuth(t *testing.T) {
	e := ovSetup(t, ovDoc("same\n"))
	e.remote(t, "same")
	out, errOut, code := e.run(t, false, "readback", "--repo", "ns/name", "--file", e.file)
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "skipping authentication")
	assert.Contains(t, out, "matches")
	calls := e.calls(t)
	require.Len(t, calls, 1)
	assert.Contains(t, calls[0], "GET")
}

func TestOverviewHTTPErrors(t *testing.T) {
	t.Run("401", func(t *testing.T) {
		e := ovSetup(t, ovDoc("x\n"))
		e.resp(t, "POST_auth", `{}`, "401")
		_, errOut, code := e.run(t, true, "sync", "--repo", "ns/name", "--file", e.file)
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "401")
		assert.Contains(t, errOut, "token")
	})
	t.Run("403", func(t *testing.T) {
		e := ovSetup(t, ovDoc("x\n"))
		e.remote(t, "old")
		e.resp(t, "PATCH_repo", `{}`, "403")
		_, errOut, code := e.run(t, true, "sync", "--repo", "ns/name", "--file", e.file)
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "403")
		assert.Contains(t, errOut, "scope")
	})
	t.Run("404", func(t *testing.T) {
		e := ovSetup(t, ovDoc("x\n"))
		e.resp(t, "GET_repo", `{}`, "404")
		_, errOut, code := e.run(t, true, "sync", "--repo", "ns/name", "--file", e.file)
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "404")
	})
}

func ovSyncPatchPath(t *testing.T, patchURL *string) string {
	t.Helper()
	e := ovSetup(t, ovDoc("hello\n"))
	e.remote(t, "old")
	shim := strings.Replace(ovCurlShim, "n=$(wc", "if [ \"$method\" = PATCH ]; then cat \"$OV_RESP_DIR/GET_after\" > \"$OV_RESP_DIR/GET_repo\"; fi\nn=$(wc", 1)
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "fakebin", "curl"), []byte(shim), 0o755))
	b, _ := json.Marshal(map[string]string{"full_description": "hello"})
	e.resp(t, "GET_after", string(b), "")
	if patchURL != nil {
		e.env = append(e.env, "DOCKERHUB_PATCH_URL="+*patchURL)
	}
	_, errOut, code := e.run(t, true, "sync", "--repo", "riftcell/epp-mock", "--file", e.file)
	require.Equal(t, 0, code, errOut)
	calls := e.calls(t)
	require.Len(t, calls, 4, strings.Join(calls, "\n"))
	assert.Contains(t, calls[1], "GET")
	assert.Contains(t, calls[1], "/v2/repositories/riftcell/epp-mock/")
	assert.Contains(t, calls[3], "/v2/repositories/riftcell/epp-mock/")
	return calls[2]
}

func TestOverviewPatchURLOverride(t *testing.T) {
	u := "http://hub.invalid/v2/namespaces/riftcell/repositories/epp-mock"
	c := ovSyncPatchPath(t, &u)
	assert.Contains(t, c, "PATCH")
	assert.Contains(t, c, u)
	assert.NotContains(t, c, "/v2/repositories/")
}

func TestOverviewPatchURLDefault(t *testing.T) {
	c := ovSyncPatchPath(t, nil)
	assert.Contains(t, c, "PATCH")
	assert.Contains(t, c, "http://hub.invalid/v2/repositories/riftcell/epp-mock/")
}

func TestOverviewPatchURLEmptyIsUnset(t *testing.T) {
	empty := ""
	c := ovSyncPatchPath(t, &empty)
	assert.Contains(t, c, "http://hub.invalid/v2/repositories/riftcell/epp-mock/")
}
