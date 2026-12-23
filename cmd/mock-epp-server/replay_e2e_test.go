//go:build unit

package main

import (
	"crypto/tls"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

const replayMarker = "recorded-by-pcap-e2e"

func TestPcapReplayEndToEnd(t *testing.T) {
	recorded := strings.Replace(recResp("c1"), "<msg>ok</msg>", "<msg>"+replayMarker+"</msg>", 1)
	recorded = strings.Replace(recorded, "</result>", "</result><resData><domain:infData xmlns:domain=\"urn:ietf:params:xml:ns:domain-1.0\"><domain:name>replayed.e2e.example</domain:name></domain:infData></resData>", 1)
	require.Contains(t, recorded, replayMarker)

	docs := []string{recLogin, recResp("l1"), recInfo, recorded}
	var pls [][]byte
	var dirs []bool
	for i, d := range docs {
		pls = append(pls, recFrames(t, d))
		dirs = append(dirs, i%2 == 0)
	}
	pcap := writeIn(t, recPcap(t, pls, dirs, false))

	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "rec.yaml")
	code, _, errOut := rec([]string{"import", "--format", "pcap", "-o", yamlPath, pcap}, "")
	require.Equal(t, 0, code, errOut)

	bin := filepath.Join(dir, "mock-epp-server")
	build := exec.Command("go", "build", "-o", bin, ".")
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())

	cmd := exec.Command(bin, "-addr", addr, "-replay", yamlPath)
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	var conn *tls.Conn
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err = tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // test against self-signed mock
		if err == nil {
			break
		}
		require.True(t, time.Now().Before(deadline), "server not ready: %v", err)
		time.Sleep(50 * time.Millisecond)
	}
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))

	greeting, err := frame.ReadFrame(conn)
	require.NoError(t, err)
	assert.Contains(t, string(greeting), "greeting")

	roundTrip := func(doc string) string {
		require.NoError(t, frame.WriteFrame(conn, []byte(doc)))
		resp, err := frame.ReadFrame(conn)
		require.NoError(t, err)
		return string(resp)
	}

	assert.Contains(t, roundTrip(recLogin), `code="1000"`)

	got := roundTrip(recInfo)
	assert.Contains(t, got, replayMarker)
	assert.Contains(t, got, "replayed.e2e.example")

	// A command absent from the recording falls through to the stateful core.
	other := strings.Replace(recInfo, "FAKE-CID", "NOT-RECORDED", 1)
	got = roundTrip(other)
	assert.NotContains(t, got, replayMarker)
}
