//go:build unit

package faults_test

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

const (
	eppOpen    = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>`
	domainNS   = "urn:ietf:params:xml:ns:domain-1.0"
	eppTimeout = 5 * time.Second
)

func eppClose(clTRID string) string { return `<clTRID>` + clTRID + `</clTRID></command></epp>` }

func loginXML(clID string) string {
	return eppOpen + `<login><clID>` + clID + `</clID><pw>secret</pw><options><version>1.0</version>` +
		`<lang>en</lang></options><svcs><objURI>` + domainNS + `</objURI></svcs></login>` + eppClose("L-1")
}

func checkXML(name string) string {
	return eppOpen + `<check><domain:check xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name></domain:check></check>` + eppClose("C-1")
}

func createXML(name string) string {
	return eppOpen + `<create><domain:create xmlns:domain="` + domainNS + `"><domain:name>` + name +
		`</domain:name><domain:period unit="y">1</domain:period><domain:registrant>c1</domain:registrant>` +
		`<domain:authInfo><domain:pw>secret</domain:pw></domain:authInfo></domain:create></create>` + eppClose("R-1")
}

// startSim starts an in-process stateful simulator.
func startSim(t *testing.T, opts ...eppmock.SimOption) *eppmock.SimServer {
	t.Helper()
	return eppmock.NewSimServer(t, opts...)
}

// dialSim opens a mutual-TLS connection to the simulator without reading the greeting.
func dialSim(t *testing.T, sim *eppmock.SimServer) *tls.Conn {
	t.Helper()
	cert, err := eppmock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	conn, err := tls.Dial("tcp", sim.Addr(), &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      sim.ClientPool,
		ServerName:   "127.0.0.1",
		MinVersion:   tls.VersionTLS12,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(eppTimeout)))
	return conn
}

// dialGreeted dials and reads the greeting.
func dialGreeted(t *testing.T, sim *eppmock.SimServer) *tls.Conn {
	t.Helper()
	conn := dialSim(t, sim)
	g, err := eppmock.ReadFrame(conn)
	require.NoError(t, err)
	require.Contains(t, string(g), "<greeting>")
	return conn
}

// send writes one frame and reads one frame.
func send(t *testing.T, conn net.Conn, xml string) string {
	t.Helper()
	require.NoError(t, eppmock.WriteFrame(conn, []byte(xml)))
	b, err := eppmock.ReadFrame(conn)
	require.NoError(t, err)
	return string(b)
}

// loginAs dials, reads the greeting and sends a login for clID. It returns the connection and the
// login response.
func loginAs(t *testing.T, sim *eppmock.SimServer, clID string) (*tls.Conn, string) {
	t.Helper()
	conn := dialGreeted(t, sim)
	return conn, send(t, conn, loginXML(clID))
}

// readAllBytes reads until the peer closes or fails, returning the bytes received. A timeout
// fails the test, any other read error just ends the read (a server that closes after a
// malformed frame may close without a clean TLS shutdown).
func readAllBytes(t *testing.T, conn net.Conn) []byte {
	t.Helper()
	data, err := io.ReadAll(conn)
	if err != nil {
		var ne net.Error
		require.False(t, errors.As(err, &ne) && ne.Timeout(), "read timed out after %d bytes", len(data))
	}
	return data
}
