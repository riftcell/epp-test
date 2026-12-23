//go:build unit

package main

import (
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/pkg/mock/rri"
)

func TestDefaultMaxFrame(t *testing.T) {
	t.Setenv(envMaxFrame, "")
	v, err := defaultMaxFrame(envMaxFrame, rri.DefaultMaxFrame)
	require.NoError(t, err)
	assert.Equal(t, 65536, v)

	t.Setenv(envMaxFrame, "2048")
	v, err = defaultMaxFrame(envMaxFrame, rri.DefaultMaxFrame)
	require.NoError(t, err)
	assert.Equal(t, 2048, v)

	t.Setenv(envMaxFrame, "  ")
	v, err = defaultMaxFrame(envMaxFrame, rri.DefaultMaxFrame)
	require.NoError(t, err)
	assert.Equal(t, 65536, v)

	for _, bad := range []string{"abc", "0", "-5"} {
		t.Setenv(envMaxFrame, bad)
		_, err = defaultMaxFrame(envMaxFrame, rri.DefaultMaxFrame)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), envMaxFrame)
	}
}

func TestHandleConnOversize(t *testing.T) {
	srv, cli := net.Pipe()
	done := make(chan struct{})
	go func() { handleConn(srv, fault.FaultProfile{}, 16, 1); close(done) }()

	hdr := make([]byte, 4)
	binary.BigEndian.PutUint32(hdr, 17)
	_, err := cli.Write(hdr)
	require.NoError(t, err)

	require.NoError(t, cli.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = cli.Read(make([]byte, 1))
	assert.Error(t, err)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return after oversize frame")
	}
}

func TestHandleConnInLimit(t *testing.T) {
	srv, cli := net.Pipe()
	done := make(chan struct{})
	go func() { handleConn(srv, fault.FaultProfile{}, 16, 1); close(done) }()
	t.Cleanup(func() { _ = cli.Close(); <-done }) //nolint:errcheck // test teardown

	payload := []byte("ACTION: LOGOUT\n\n")
	require.Len(t, payload, 16)
	require.NoError(t, rri.WriteRRIFrame(cli, payload))
	require.NoError(t, cli.SetReadDeadline(time.Now().Add(2*time.Second)))
	resp, err := rri.ReadRRIFrame(cli)
	require.NoError(t, err)
	assert.Contains(t, string(resp), "RESULT: success")
}
