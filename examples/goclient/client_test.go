//go:build unit

// Package goclient_test shows how to test your own Go EPP client against the
// in-process mock EPP server. myClient stands in for your client library.
package goclient_test

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
)

// myClient is a minimal EPP client: TLS connection plus 4-byte length framing.
type myClient struct{ conn net.Conn }

// Implement the sub-interfaces you need. Implement the full registrar.Registrar
// to run the YAML conformance scenarios via pkg/runner.
var _ registrar.DomainChecker = (*myClient)(nil)

func dial(ctx context.Context, addr string, cfg *tls.Config) (*myClient, error) {
	conn, err := (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	if _, err := epp_mock.ReadFrame(conn); err != nil { // discard the greeting
		_ = conn.Close() // already returning the read error
		return nil, fmt.Errorf("read greeting: %w", err)
	}
	return &myClient{conn: conn}, nil
}

// checkResponse matches only the local names we need; encoding/xml ignores the
// namespace when the tag carries none.
type checkResponse struct {
	Names []struct {
		Name  string `xml:",chardata"`
		Avail string `xml:"avail,attr"`
	} `xml:"response>resData>chkData>cd>name"`
}

// CheckDomain sends an RFC 5731 domain:check and parses the availability flags.
func (c *myClient) CheckDomain(_ context.Context, names ...string) ([]registrar.DomainResult, error) {
	req := `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check>` +
		`<domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">`
	for _, n := range names {
		req += "<domain:name>" + n + "</domain:name>"
	}
	req += `</domain:check></check><clTRID>test-1</clTRID></command></epp>`

	if err := epp_mock.WriteFrame(c.conn, []byte(req)); err != nil {
		return nil, fmt.Errorf("write domain:check: %w", err)
	}
	body, err := epp_mock.ReadFrame(c.conn)
	if err != nil {
		return nil, fmt.Errorf("read domain:check response: %w", err)
	}
	var resp checkResponse
	if err := xml.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse domain:check response: %w", err)
	}
	results := make([]registrar.DomainResult, 0, len(resp.Names))
	for _, n := range resp.Names {
		available := n.Avail == "1" || n.Avail == "true"
		results = append(results, registrar.DomainResult{Name: n.Name, Available: &available})
	}
	return results, nil
}

var greetingXML = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><greeting><svID>Mock</svID>` +
	`<svDate>2026-01-01T00:00:00.0Z</svDate><svcMenu><version>1.0</version><lang>en</lang>` +
	`<objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcMenu></greeting></epp>`)

var checkRespXML = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>ok</msg></result>` +
	`<resData><domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:cd>` +
	`<domain:name avail="1">example.com</domain:name></domain:cd></domain:chkData></resData></response></epp>`)

func TestMyClientCheckDomain(t *testing.T) {
	srv := epp_mock.NewMockEPPServer(t)
	clientCert, err := epp_mock.GenerateClientCert(srv.CAKey, srv.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      srv.ClientPool,
		ServerName:   "127.0.0.1",
		MinVersion:   tls.VersionTLS12,
	}

	// The in-process mock does not auto-greet: queue the greeting, then the reply.
	srv.InjectPoll(greetingXML)
	srv.Expect <- checkRespXML

	c, err := dial(context.Background(), srv.Addr(), tlsCfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.conn.Close() }) // lets the mock handler exit promptly

	results, err := c.CheckDomain(context.Background(), "example.com")
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.NotNil(t, results[0].Available)
	assert.True(t, *results[0].Available)

	select {
	case frame := <-srv.Received:
		assert.Contains(t, string(frame), "<domain:check")
		assert.Contains(t, string(frame), "example.com")
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for the frame received by the mock")
	}
}
