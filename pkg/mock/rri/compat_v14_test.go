//go:build unit

package rri_test

import (
	"bytes"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/rri"
)

// v1.4.0 truth; phase 35 (RRI stateful) may change this only through a
// documented exception, the guard scripts/check-golden-v14.sh will fail
// otherwise.

var updateRRILibCompat = flag.Bool("update-rri-compat", false, "regenerate v1.4.0 RRI library compat golden (run once against v1.4.0 code)")

func TestRRICompatV14_LibraryTranscript(t *testing.T) {
	srv := rri.NewMockRRIServer(t)
	srv.AddUser("DENIC-Test", "s3cr3t")
	srv.Expect <- []byte("RESULT: success\nSTID: scripted-1\nDOMAIN: example.de\n")
	srv.Expect <- []byte("RESULT: success\nSTID: scripted-2\n")

	conn, err := net.Dial("tcp", srv.Addr())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	frames := []string{
		"version: 5.0\naction: CHECK\ndomain: before-login.de\n",
		string(loginFrame("DENIC-Test", "s3cr3t")),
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

	path := filepath.Join("testdata", "compat", "v1.4.0-rri-library-transcript.golden")
	if *updateRRILibCompat {
		require.NoError(t, os.WriteFile(path, b.Bytes(), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), b.String())
}
