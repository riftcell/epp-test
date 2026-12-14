//go:build unit

package nicat_test

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/riftcell/epp-test/pkg/config"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/registrar/nicat"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// greetingXML is a minimal valid EPP greeting payload.
var greetingXML = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0" xmlns:epp="urn:ietf:params:xml:ns:epp-1.0">
  <greeting>
    <svID>EPP Mock Server</svID>
    <svDate>2026-06-27T12:00:00.0Z</svDate>
    <svcMenu>
      <version>1.0</version>
      <lang>en</lang>
      <objURI>urn:ietf:params:xml:ns:domain-1.0</objURI>
      <objURI>urn:ietf:params:xml:ns:contact-1.0</objURI>
      <objURI>urn:ietf:params:xml:ns:host-1.0</objURI>
    </svcMenu>
  </greeting>
</epp>`)

// loginOKXML is a result code 1000 response to the epp:login command.
var loginOKXML = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0" xmlns:epp="urn:ietf:params:xml:ns:epp-1.0">
  <response>
    <result code="1000">
      <msg>Command completed successfully</msg>
    </result>
    <trID>
      <clTRID>gsd-nicat-1</clTRID>
      <svTRID>mock-svtrid-001</svTRID>
    </trID>
  </response>
</epp>`)

// successXML is a generic 1000 response.
var successXML = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0" xmlns:epp="urn:ietf:params:xml:ns:epp-1.0">
  <response>
    <result code="1000">
      <msg>Command completed successfully</msg>
    </result>
    <trID>
      <clTRID>gsd-nicat-2</clTRID>
      <svTRID>mock-svtrid-002</svTRID>
    </trID>
  </response>
</epp>`)

// newAdapter creates a MockEPPServer and a NiCATAdapter wired to it.
func newAdapter(t *testing.T) (*nicat.NiCATAdapter, *epp_mock.MockEPPServer) {
	t.Helper()

	srv := epp_mock.NewMockEPPServer(t)

	clientCert, err := epp_mock.GenerateClientCert(srv.CAKey, srv.CACert)
	require.NoError(t, err, "GenerateClientCert")

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      srv.ClientPool,
		ServerName:   "127.0.0.1",
	}

	host, portStr, err := net.SplitHostPort(srv.Addr())
	require.NoError(t, err, "parse mock server addr")
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err, "parse port")

	cfg := config.RegistrarConfig{
		Host:     host,
		Port:     port,
		Username: "u",
		Password: "p",
	}

	adapter, err := nicat.NewNiCATAdapter(cfg, epp.WithTLSConfig(tlsCfg))
	require.NoError(t, err, "NewNiCATAdapter")

	t.Cleanup(func() {
		_ = adapter.Close()
	})

	return adapter, srv
}

// scriptLogin scripts the login handshake and performs Login.
func scriptLogin(t *testing.T, srv *epp_mock.MockEPPServer, adapter *nicat.NiCATAdapter) {
	t.Helper()
	srv.InjectPoll(greetingXML)
	srv.Expect <- loginOKXML

	err := adapter.Login(context.Background())
	require.NoError(t, err, "Login must succeed before running operations")
}

// TestLogin_Success verifies login succeeds against MockEPPServer.
func TestLogin_Success(t *testing.T) {
	adapter, srv := newAdapter(t)

	srv.InjectPoll(greetingXML)
	srv.Expect <- loginOKXML

	err := adapter.Login(context.Background())
	require.NoError(t, err, "Login must succeed")
}

// frameWith returns the first received frame containing marker.
func frameWith(t *testing.T, srv *epp_mock.MockEPPServer, marker string) string {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case f := <-srv.Received:
			if strings.Contains(string(f), marker) {
				return string(f)
			}
		case <-deadline:
			t.Fatalf("timeout: no received frame contained %q", marker)
			return ""
		}
	}
}

func testReport() nicat.VerificationReport {
	return nicat.VerificationReport{
		Result:           "success",
		VerificationDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Method:           "ID-Check",
	}
}

const wantReport = `<verification:report><verification:result>success</verification:result>` +
	`<verification:verificationDate>2026-01-01T00:00:00Z</verification:verificationDate>` +
	`<verification:method>ID-Check</verification:method></verification:report>`

func createReq(ext map[string]any) registrar.ContactCreateRequest {
	return registrar.ContactCreateRequest{
		ID: "NICAT-1", Name: "John Doe", Email: "jdoe@example.at",
		CountryCode: "AT", AuthInfo: "secret", Extensions: ext,
	}
}

// TestCreateContact_InjectsAtExtVerification proves CreateContact with a report sends
// verification:create in the XSD namespace (REG-03).
func TestCreateContact_InjectsAtExtVerification(t *testing.T) {
	for name, val := range map[string]any{"value": testReport(), "pointer": func() any { r := testReport(); return &r }()} {
		t.Run(name, func(t *testing.T) {
			adapter, srv := newAdapter(t)
			scriptLogin(t, srv, adapter)
			srv.Expect <- successXML

			result, err := adapter.CreateContact(context.Background(), createReq(map[string]any{nicat.VerificationNS: val}))
			require.NoError(t, err)
			assert.Equal(t, "NICAT-1", result.ID)

			frame := frameWith(t, srv, "contact:create")
			assert.Contains(t, frame, `<verification:create xmlns:verification="http://www.nic.at/xsd/at-ext-verification-1.0">`+wantReport+`</verification:create>`)
			assert.NotContains(t, frame, "urn:ietf:params:xml:ns:at-ext-verification-1.0")
			assert.NotContains(t, frame, "ax:create")
		})
	}
}

// TestCreateContact_NoReportNoExtension proves no extension is sent without a report.
func TestCreateContact_NoReportNoExtension(t *testing.T) {
	adapter, srv := newAdapter(t)
	scriptLogin(t, srv, adapter)
	srv.Expect <- successXML

	_, err := adapter.CreateContact(context.Background(), createReq(nil))
	require.NoError(t, err)

	frame := frameWith(t, srv, "contact:create")
	assert.NotContains(t, frame, "verification:")
	assert.NotContains(t, frame, "extension")
}

// TestUpdateContact_InjectsVerificationUpdate proves UpdateContact sends verification:update.
func TestUpdateContact_InjectsVerificationUpdate(t *testing.T) {
	adapter, srv := newAdapter(t)
	scriptLogin(t, srv, adapter)
	srv.Expect <- successXML

	_, err := adapter.UpdateContact(context.Background(), registrar.ContactUpdateRequest{
		ID:         "NICAT-1",
		Extensions: map[string]any{nicat.VerificationNS: testReport()},
	})
	require.NoError(t, err)

	frame := frameWith(t, srv, "contact:update")
	assert.Contains(t, frame, `<verification:update xmlns:verification="http://www.nic.at/xsd/at-ext-verification-1.0">`+wantReport+`</verification:update>`)
	assert.NotContains(t, frame, "ax:create")
}
