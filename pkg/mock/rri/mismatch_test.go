//go:build unit

package rri_test

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/rri"
)

func TestMismatchScripted(t *testing.T) {
	domReq := map[string][]string{"action": {"INFO"}, "domain": {"x.de"}}
	hdlReq := map[string][]string{"action": {"CHECK"}, "handle": {"DENIC-1-P1"}}
	cases := []struct {
		name   string
		fields map[string][]string
		resp   string
		app    bool
		want   string
	}{
		{"rewrite domain", domReq, "RESULT: success\nDomain: x.de\nDomain-Ace: x.de\nSTID: 1\n", false,
			"RESULT: success\nDomain: mismatch-x.de\nDomain-Ace: mismatch-x.de\nSTID: 1\n"},
		{"rewrite handle", hdlReq, "RESULT: success\nHandle: DENIC-1-P1\n", false, "RESULT: success\nHandle: mismatch-DENIC-1-P1\n"},
		{"exempt without name", domReq, "RESULT: success\nSTID: 1\n", false, "RESULT: success\nSTID: 1\n"},
		{"append domain", domReq, "RESULT: success\nSTID: 1\n", true,
			"RESULT: success\nSTID: 1\nDomain: mismatch-x.de\nDomain-Ace: mismatch-x.de\n"},
		{"append handle", hdlReq, "RESULT: success\n", true, "RESULT: success\nHandle: mismatch-DENIC-1-P1\n"},
		{"create unchanged", map[string][]string{"action": {"CREATE"}, "domain": {"x.de"}}, "RESULT: success\nDomain: x.de\n", true, "RESULT: success\nDomain: x.de\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, string(rri.MismatchScripted(c.fields, []byte(c.resp), c.app)))
		})
	}
}

func scriptedLogin(t *testing.T, srv *rri.MockRRIServer) net.Conn {
	t.Helper()
	srv.AddUser("u", "p")
	conn, err := net.Dial("tcp", srv.Addr())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, rri.WriteRRIFrame(conn, []byte("action: LOGIN\nuser: u\npassword: "+md5HexTest("p")+"\n")))
	_, err = rri.ReadRRIFrame(conn)
	require.NoError(t, err)
	return conn
}

func TestSetFaultMismatchScripted(t *testing.T) {
	srv := rri.NewMockRRIServer(t)
	srv.SetFaultMismatch("domain:info")
	conn := scriptedLogin(t, srv)
	ask := func(req, resp string) string {
		srv.Expect <- []byte(resp)
		require.NoError(t, rri.WriteRRIFrame(conn, []byte(req)))
		b, err := rri.ReadRRIFrame(conn)
		require.NoError(t, err)
		return string(b)
	}
	assert.Equal(t, "RESULT: success\nDomain: mismatch-x.de\n", ask("action: INFO\ndomain: x.de\n", "RESULT: success\nDomain: x.de\n"))
	assert.Equal(t, "RESULT: success\nDomain: x.de\n", ask("action: CHECK\ndomain: x.de\n", "RESULT: success\nDomain: x.de\n"))
	assert.Equal(t, "RESULT: success\nSTID: 9\n", ask("action: INFO\ndomain: x.de\n", "RESULT: success\nSTID: 9\n"))
}

func TestScriptedUnchangedWithoutSetter(t *testing.T) {
	srv := rri.NewMockRRIServer(t)
	conn := scriptedLogin(t, srv)
	srv.Expect <- []byte("RESULT: success\nDomain: x.de\n")
	require.NoError(t, rri.WriteRRIFrame(conn, []byte("action: INFO\ndomain: x.de\n")))
	b, err := rri.ReadRRIFrame(conn)
	require.NoError(t, err)
	assert.Equal(t, "RESULT: success\nDomain: x.de\n", string(b))
}
