//go:build unit

package xsd_test

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	"github.com/riftcell/epp-test/pkg/registrar/epp"
)

const (
	eppOpen  = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>`
	domainNS = "urn:ietf:params:xml:ns:domain-1.0"
	hostNS   = "urn:ietf:params:xml:ns:host-1.0"
)

func eppClose(clTRID string) string { return `<clTRID>` + clTRID + `</clTRID></command></epp>` }

// invalidHostCreate is a host:create with an empty host name. host:name must not be empty.
const invalidHostCreate = eppOpen + `<create><host:create xmlns:host="` + hostNS + `"><host:name></host:name></host:create></create>` +
	`<clTRID>XSD-1</clTRID></command></epp>`

func loginXML(clID string) string {
	return eppOpen + `<login><clID>` + clID + `</clID><pw>secret-pw-1</pw><options><version>1.0</version>` +
		`<lang>en</lang></options><svcs><objURI>` + domainNS + `</objURI></svcs></login>` + eppClose("L-001")
}

func hostCheckXML(name string) string {
	return eppOpen + `<check><host:check xmlns:host="` + hostNS + `"><host:name>` + name + `</host:name></host:check></check>` + eppClose("HC-1")
}

func hostInfoXML(name string) string {
	return eppOpen + `<info><host:info xmlns:host="` + hostNS + `"><host:name>` + name + `</host:name></host:info></info>` + eppClose("HI-1")
}

func dial(t *testing.T, sim *eppmock.SimServer) *tls.Conn {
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
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	return conn
}

func send(t *testing.T, conn net.Conn, xml string) string {
	t.Helper()
	require.NoError(t, eppmock.WriteFrame(conn, []byte(xml)))
	b, err := eppmock.ReadFrame(conn)
	require.NoError(t, err)
	return string(b)
}

// rejectReply is the exact reply to invalidHostCreate. The docs copy it from here.
const rejectReply = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="2001"><msg>Command syntax error</msg>` +
	`<extValue><value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:undef>name</epp:undef></value>` +
	`<reason>name line 1: value &#34;&#34; has length 0, below the minimum 1</reason></extValue></result>` +
	`<trID><clTRID>XSD-1</clTRID><svTRID>mock-2</svTRID></trID></response></epp>`

// serverOptionSnippet is the Go option block shown in the doc; TestMockRejectsSchemaInvalidRequest runs the same call.
const serverOptionSnippet = `sim := eppmock.NewSimServer(t, eppmock.WithValidateRequests("reject"))`

// clientRefuseSnippet is the client block shown in the doc; TestClientRefusesSchemaInvalidRequest runs the same calls.
const clientRefuseSnippet = `a, _ := epp.NewGenericEPPAdapter("generic", cfg,
    epp.WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
_, err := a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "schema-test.example", Period: 999})
var se *registrar.SchemaError
errors.As(err, &se) // se.Direction == "request"; nothing was written to the connection`

// TestMockRejectsSchemaInvalidRequest shows --validate-requests=reject: the mock answers 2001 "Command syntax
// error" with an extValue naming the offending element, keeps the session open and does not change state.
func TestMockRejectsSchemaInvalidRequest(t *testing.T) {
	sim := eppmock.NewSimServer(t, eppmock.WithValidateRequests("reject"))
	conn := dial(t, sim)
	_, err := eppmock.ReadFrame(conn) // greeting
	require.NoError(t, err)
	require.Contains(t, send(t, conn, loginXML("reg-a")), `code="1000"`)

	got := send(t, conn, invalidHostCreate)
	assert.Contains(t, got, rejectReply)
	assert.Contains(t, got, `code="2001"`)
	assert.Contains(t, got, `<msg>Command syntax error</msg>`)
	assert.Contains(t, got, `<extValue>`)
	assert.Contains(t, got, `<epp:undef>name</epp:undef>`, "extValue value is the offending element's local name")
	assert.Contains(t, got, `below the minimum 1`)

	// The session is still open and the next, valid command works.
	assert.Contains(t, send(t, conn, hostCheckXML("ns1.example.com")), `code="1000"`)
	// Nothing was created by the rejected frame.
	assert.Contains(t, send(t, conn, hostInfoXML("ns1.example.com")), `code="2303"`)

	// A rejected request with a name still does not touch the registry: bad address type attribute.
	badAddr := eppOpen + `<create><host:create xmlns:host="` + hostNS + `"><host:name>ns9.example.com</host:name>` +
		`<host:addr ip="v9">192.0.2.1</host:addr></host:create></create>` + eppClose("XSD-2")
	assert.Contains(t, send(t, conn, badAddr), `code="2001"`)
	assert.Contains(t, send(t, conn, hostInfoXML("ns9.example.com")), `code="2303"`)
}

// TestClientRefusesSchemaInvalidRequest shows epp.WithValidation with Requests reject: the client returns a
// *registrar.SchemaError and sends nothing, so the mock never sees the frame.
func TestClientRefusesSchemaInvalidRequest(t *testing.T) {
	sim := eppmock.NewSimServer(t, eppmock.WithValidateRequests("reject"))
	cert, err := eppmock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	host, portStr, err := net.SplitHostPort(sim.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "usr", Password: "secret-pw-1"}
	a, err := epp.NewGenericEPPAdapter("generic", cfg,
		epp.WithTLSConfig(&tls.Config{Certificates: []tls.Certificate{cert}, RootCAs: sim.ClientPool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}),
		epp.WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	ctx := context.Background()
	require.NoError(t, a.Login(ctx))

	// Period 999 is above the schema maximum of 99.
	_, err = a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "schema-test.example", Registrant: "reg-c1", AuthInfo: "secret-pw-1", Period: 999})
	var se *registrar.SchemaError
	require.ErrorAs(t, err, &se)
	assert.Equal(t, "request", se.Direction)

	// The session survives and a valid command still goes through.
	_, err = a.CheckDomain(ctx, "schema-test.example")
	require.NoError(t, err)
}
