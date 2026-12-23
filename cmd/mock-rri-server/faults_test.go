//go:build unit

package main

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/pkg/mock/rri"
)

func TestLoadFaultProfileMalformedAndSplit(t *testing.T) {
	_, err := loadFaultProfile("", "", "", 0, "", 0, "garbage", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "malformed_frame")

	p, err := loadFaultProfile("", "", "", 0, "50ms-500ms", 0, "length_huge", "8,10ms")
	require.NoError(t, err)
	assert.Equal(t, "length_huge", p.MalformedFrame)
	assert.Equal(t, "8,10ms", p.SplitWrites)

	_, err = loadFaultProfile("", "", "", 0, "", 0, "", "0")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "split_writes")

	path := filepath.Join(t.TempDir(), "p.yaml")
	require.NoError(t, os.WriteFile(path, []byte("malformed_frame: truncate_close\nsplit_writes: \"4\"\n"), 0o600))
	p, err = loadFaultProfile(path, "", "", 0, "", 0, "", "")
	require.NoError(t, err)
	assert.Equal(t, "truncate_close", p.MalformedFrame)
	assert.Equal(t, "4", p.SplitWrites)
}

func TestParseSeed(t *testing.T) {
	n, err := parseSeed("42")
	require.NoError(t, err)
	assert.Equal(t, uint64(42), n)
	_, err = parseSeed("-1")
	require.Error(t, err)
	_, err = parseSeed("abc")
	require.Error(t, err)
}

// startRRI serves one connection of handleConn over TCP and returns a dialled client.
func startRRI(t *testing.T, profile fault.FaultProfile, seed uint64) net.Conn {
	t.Helper()
	require.NoError(t, profile.ParseDurations())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleConn(c, profile, 65536, seed)
		}
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	return c
}

func send(t *testing.T, c net.Conn, action string) {
	t.Helper()
	require.NoError(t, rri.WriteRRIFrame(c, []byte("action: "+action+"\n")))
}

func readFrame(t *testing.T, c net.Conn) []byte {
	t.Helper()
	b, err := rri.ReadRRIFrame(c)
	require.NoError(t, err)
	return b
}

func TestMalformedKindsOnWire(t *testing.T) {
	for _, kind := range []string{"length_overflow", "length_huge", "zero_length", "short_header", "truncate_close"} {
		t.Run(kind, func(t *testing.T) {
			c := startRRI(t, fault.FaultProfile{MalformedFrame: kind}, 1)
			send(t, c, "LOGIN")
			readFrame(t, c) // login response is never corrupted
			send(t, c, "CHECK")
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
				require.GreaterOrEqual(t, len(got), 4)
				n := int(binary.BigEndian.Uint32(got[:4]))
				assert.Equal(t, n-100, len(got)-4)
			case "truncate_close":
				require.GreaterOrEqual(t, len(got), 4)
				n := int(binary.BigEndian.Uint32(got[:4]))
				assert.Equal(t, n/2, len(got)-4)
			}
		})
	}
}

func TestPerOpMalformedFrame(t *testing.T) {
	p := fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain", MalformedFrame: "zero_length"}}}
	c := startRRI(t, p, 1)
	send(t, c, "LOGIN")
	readFrame(t, c)
	require.NoError(t, rri.WriteRRIFrame(c, []byte("action: CHECK\nobject: contact\n")))
	readFrame(t, c) // does not match, normal response
	require.NoError(t, rri.WriteRRIFrame(c, []byte("action: CHECK\nobject: domain\n")))
	got, err := io.ReadAll(c)
	require.NoError(t, err)
	assert.Equal(t, []byte{0, 0, 0, 0}, got)
}

type recConn struct {
	net.Conn
	sizes []int
}

func (r *recConn) Write(b []byte) (int, error) {
	r.sizes = append(r.sizes, len(b))
	return r.Conn.Write(b) //nolint:wrapcheck // test helper
}

func TestSplitWritesOnWire(t *testing.T) {
	srv, cli := net.Pipe()
	rec := &recConn{Conn: srv}
	p := fault.FaultProfile{SplitWrites: "5"}
	require.NoError(t, p.ParseDurations())
	done := make(chan struct{})
	go func() { handleConn(rec, p, 65536, 1); close(done) }()
	require.NoError(t, cli.SetDeadline(time.Now().Add(5*time.Second)))

	send(t, cli, "LOGIN")
	first := make([]byte, 5)
	_, err := io.ReadFull(cli, first)
	require.NoError(t, err)
	// header (4 bytes) plus 1 payload byte
	assert.Positive(t, binary.BigEndian.Uint32(first[:4]))
	assert.Equal(t, byte('R'), first[4])
	rest, err := io.ReadAll(io.LimitReader(cli, int64(binary.BigEndian.Uint32(first[:4]))-1))
	require.NoError(t, err)
	assert.NotEmpty(t, rest)

	send(t, cli, "LOGOUT")
	_, err = io.ReadAll(cli)
	require.NoError(t, err)
	<-done
	for _, n := range rec.sizes {
		assert.LessOrEqual(t, n, 5)
	}
	assert.Equal(t, 5, rec.sizes[0])
}

func TestProbeTakesNoSequence(t *testing.T) {
	connSeq.Store(0)
	p := fault.FaultProfile{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleConn(c, p, 65536, 9)
		}
	}()
	for range 5 {
		c, err := net.Dial("tcp", ln.Addr().String())
		require.NoError(t, err)
		require.NoError(t, c.Close())
	}
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, uint64(0), connSeq.Load())

	c, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	send(t, c, "LOGIN")
	readFrame(t, c)
	assert.Equal(t, uint64(1), connSeq.Load())
}

func TestSeededDelayReproducible(t *testing.T) {
	p := fault.FaultProfile{ResponseDelay: "50ms-500ms"}
	require.NoError(t, p.ParseDurations())
	draw := func(conn uint64) []time.Duration {
		e := fault.NewFaultEngine(p, fault.WithFraming(fault.FramingRRI))
		e.Reseed(42, conn)
		var out []time.Duration
		for range 4 {
			_, d := e.OnOperation("x")
			out = append(out, d)
		}
		return out
	}
	assert.Equal(t, draw(1), draw(1))
	assert.NotEqual(t, draw(1), draw(2))
	for _, d := range draw(1) {
		assert.GreaterOrEqual(t, d, 50*time.Millisecond)
		assert.LessOrEqual(t, d, 500*time.Millisecond)
	}
}
