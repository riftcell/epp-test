//go:build unit

package faults_test

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rriSplit is the value of -split-writes (FAULT-09 for RRI): pieces of 5 bytes with a 10ms pause.
// The pause matters: without it TCP may merge the pieces before the client reads them.
const rriSplit = "5,10ms"

var (
	rriBuildOnce sync.Once
	rriBinDir    string
	rriBinPath   string
	errRRIBuild  error
)

// rriBinary builds cmd/mock-rri-server once per test run. No network or docker is needed.
func rriBinary(t *testing.T) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not found")
	}
	rriBuildOnce.Do(func() {
		_, file, _, _ := runtime.Caller(0)
		root := filepath.Join(filepath.Dir(file), "..", "..")
		rriBinDir, errRRIBuild = os.MkdirTemp("", "rri-faults-")
		if errRRIBuild != nil {
			return
		}
		rriBinPath = filepath.Join(rriBinDir, "mock-rri-server")
		cmd := exec.Command(goBin, "build", "-o", rriBinPath, "./cmd/mock-rri-server") //nolint:gosec // fixed arguments
		cmd.Dir = root
		if out, berr := cmd.CombinedOutput(); berr != nil {
			errRRIBuild = errors.New("go build mock-rri-server: " + berr.Error() + ": " + string(out))
		}
	})
	require.NoError(t, errRRIBuild)
	return rriBinPath
}

// startRRIServer starts mock-rri-server with extra flags and returns its address.
func startRRIServer(t *testing.T, args ...string) string {
	t.Helper()
	bin := rriBinary(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())

	cmd := exec.Command(bin, append([]string{"-addr", addr}, args...)...) //nolint:gosec // test binary built above
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	require.Eventually(t, func() bool {
		c, derr := net.Dial("tcp", addr)
		if derr != nil {
			return false
		}
		_ = c.Close()
		return true
	}, 10*time.Second, 50*time.Millisecond, "mock-rri-server did not start listening")
	return addr
}

// writeRRI writes one RRI frame: the 4-byte big-endian header counts the payload only.
func writeRRI(t *testing.T, c net.Conn, payload string) {
	t.Helper()
	buf := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(buf, uint32(len(payload))) //nolint:gosec // short test payload
	copy(buf[4:], payload)
	_, err := c.Write(buf)
	require.NoError(t, err)
}

func readRRI(t *testing.T, c net.Conn) string {
	t.Helper()
	var hdr [4]byte
	_, err := io.ReadFull(c, hdr[:])
	require.NoError(t, err)
	body := make([]byte, binary.BigEndian.Uint32(hdr[:]))
	_, err = io.ReadFull(c, body)
	require.NoError(t, err)
	return string(body)
}

func dialRRI(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	return c
}

// TestRRIMalformedKinds runs the real mock-rri-server with -malformed-frame (FAULT-11). The LOGIN
// response is intact; the first query response is corrupted.
func TestRRIMalformedKinds(t *testing.T) {
	for _, kind := range []string{"length_overflow", "length_huge", "zero_length", "short_header", "truncate_close"} {
		t.Run(kind, func(t *testing.T) {
			addr := startRRIServer(t, "-malformed-frame", kind)
			c := dialRRI(t, addr)
			writeRRI(t, c, "action: LOGIN\n")
			readRRI(t, c)
			writeRRI(t, c, "action: CHECK\n")
			got, err := io.ReadAll(c)
			require.NoError(t, err)

			switch kind {
			case "length_huge":
				assert.Equal(t, []byte{0xFF, 0xFF, 0xFF, 0xFF}, got)
			case "zero_length":
				assert.Equal(t, []byte{0, 0, 0, 0}, got)
			case "short_header":
				assert.Len(t, got, 2)
			case "length_overflow":
				// RRI header counts the payload only: it claims 100 bytes more than follow.
				require.GreaterOrEqual(t, len(got), 4)
				claimed := int(binary.BigEndian.Uint32(got[:4]))
				assert.Equal(t, claimed-100, len(got)-4)
			case "truncate_close":
				require.GreaterOrEqual(t, len(got), 4)
				claimed := int(binary.BigEndian.Uint32(got[:4]))
				assert.Equal(t, claimed/2, len(got)-4)
			}
		})
	}
}

// recordingConn is defined in split_writes_test.go; the RRI test reuses it to see the size of each read.
func TestRRISplitWrites(t *testing.T) {
	addr := startRRIServer(t, "-split-writes", rriSplit)
	c := dialRRI(t, addr)
	rec := &recordingConn{Conn: c}

	writeRRI(t, rec, "action: LOGIN\n")
	login := readRRIRecorded(t, rec)
	assert.Contains(t, login, "RESULT")
	writeRRI(t, rec, "action: CHECK\n")
	readRRIRecorded(t, rec)

	require.Greater(t, len(rec.sizes), 4)
	for _, n := range rec.sizes {
		assert.LessOrEqual(t, n, 5, "reads of "+strconv.Itoa(n)+" bytes exceed the 5-byte pieces")
	}
}

// readRRIRecorded reads one RRI frame with large reads so every Read shows one server write.
func readRRIRecorded(t *testing.T, c *recordingConn) string {
	t.Helper()
	buf := make([]byte, 4096)
	var got []byte
	for len(got) < 4 || len(got) < 4+int(binary.BigEndian.Uint32(got[:4])) {
		n, err := c.Read(buf)
		require.NoError(t, err)
		got = append(got, buf[:n]...)
	}
	return string(got[4:])
}
