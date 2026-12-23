//go:build unit

package main

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/rri"
)

// v1.4.0 truth; phase 35 (RRI stateful) may change this only through a
// documented exception, the guard scripts/check-golden-v14.sh will fail
// otherwise.

var updateRRICompat = flag.Bool("update-rri-compat", false, "regenerate v1.4.0 RRI compat goldens (run once against v1.4.0 code)")

var (
	logTimestampRe = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)
	listenAddrRe   = regexp.MustCompile(`listening on \S+`)
)

func buildRRIBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "mock-rri-server")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	return bin
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}

// runRRITranscript starts a fresh server process, plays LOGIN, a query and
// LOGOUT, and returns the wire transcript and the normalised banner lines.
func runRRITranscript(t *testing.T, bin string, useEnv bool) (transcript, banner string) {
	t.Helper()
	addr := freeAddr(t)
	cmd := exec.Command(bin)
	cmd.Env = os.Environ()
	if useEnv {
		cmd.Env = append(cmd.Env, "RRI_MOCK_ADDR="+addr)
	} else {
		cmd.Args = append(cmd.Args, "-addr", addr)
	}
	stderr, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	sc := bufio.NewScanner(stderr)
	var lines []string
	for i := 0; i < 2 && sc.Scan(); i++ {
		l := logTimestampRe.ReplaceAllString(sc.Text(), "")
		l = listenAddrRe.ReplaceAllString(l, "listening on <addr>")
		lines = append(lines, l)
	}
	banner = strings.Join(lines, "\n") + "\n"

	var conn net.Conn
	require.Eventually(t, func() bool {
		c, derr := net.Dial("tcp", addr)
		if derr != nil {
			return false
		}
		conn = c
		return true
	}, 5*time.Second, 20*time.Millisecond)
	t.Cleanup(func() { _ = conn.Close() })

	sum := md5.Sum([]byte("secret"))
	pw := hex.EncodeToString(sum[:])
	frames := []string{
		"version: 5.0\naction: LOGIN\nuser: DENIC-1000042\npassword: " + pw + "\n",
		"version: 5.0\naction: CHECK\nobject: domain\ndomain: example.de\n",
		"version: 5.0\naction: LOGOUT\n",
	}
	var b bytes.Buffer
	for _, f := range frames {
		require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
		require.NoError(t, rri.WriteRRIFrame(conn, []byte(f)))
		resp, rerr := rri.ReadRRIFrame(conn)
		require.NoError(t, rerr)
		fmt.Fprintf(&b, ">> %q\n<< %q\n", f, string(resp))
	}
	return b.String(), banner
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "compat", name)
	if *updateRRICompat {
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), got)
}

func TestRRICompatV14_BinaryEnvStart(t *testing.T) {
	bin := buildRRIBinary(t)
	transcript, banner := runRRITranscript(t, bin, true)
	checkGolden(t, "v1.4.0-rri-transcript.golden", transcript)
	checkGolden(t, "v1.4.0-rri-banner.golden", banner)
}

func TestRRICompatV14_BinaryFlagStart(t *testing.T) {
	bin := buildRRIBinary(t)
	transcript, banner := runRRITranscript(t, bin, false)
	if !*updateRRICompat {
		checkGolden(t, "v1.4.0-rri-transcript.golden", transcript)
		checkGolden(t, "v1.4.0-rri-banner.golden", banner)
	}
}
