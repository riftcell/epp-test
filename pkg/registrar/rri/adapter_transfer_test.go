//go:build unit

package rri_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	rri_mock "github.com/riftcell/epp-test/pkg/mock/rri"
	"github.com/riftcell/epp-test/pkg/registrar"
	"github.com/riftcell/epp-test/pkg/registrar/denic"
	pkgrri "github.com/riftcell/epp-test/pkg/registrar/rri"
)

// sendTransfer scripts one success reply, runs TransferDomain and returns the parsed frame.
func sendTransfer(t *testing.T, srv *rri_mock.MockRRIServer, a *pkgrri.RRIAdapter, req registrar.DomainTransferRequest) (map[string][]string, registrar.DomainResult, error) {
	t.Helper()
	loginAndDrain(t, srv, a)
	srv.Expect <- []byte("RESULT: success\nSTID: mock-t\n")
	res, err := a.TransferDomain(context.Background(), req)
	var frame []byte
	select {
	case frame = <-srv.Received:
	default:
	}
	return rri_mock.ParseKV(string(frame)), res, err
}

func TestTransferAuthInfo1Expiry(t *testing.T) {
	srv, a := newTestAdapter(t)
	f, _, err := sendTransfer(t, srv, a, registrar.DomainTransferRequest{
		Name: "x.de", Op: "authinfo1", AuthInfo: "secret-code", AuthInfoExpire: "2026-01-20",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"CREATE-AUTHINFO1"}, f["action"])
	require.Len(t, f["authinfoexpire"], 1)
	assert.Contains(t, f["authinfoexpire"][0], "20260120")

	srv2, a2 := newTestAdapter(t)
	f, _, err = sendTransfer(t, srv2, a2, registrar.DomainTransferRequest{Name: "x.de", Op: "authinfo1", AuthInfo: "c"})
	require.NoError(t, err)
	require.Len(t, f["authinfoexpire"], 1)
	want := time.Now().Add(5 * 24 * time.Hour).UTC().Format("20060102")
	assert.Contains(t, f["authinfoexpire"][0], want)
}

func TestTransferAuthInfo1InvalidDate(t *testing.T) {
	srv, a := newTestAdapter(t)
	loginAndDrain(t, srv, a)
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: "x.de", Op: "authinfo1", AuthInfoExpire: "soon"})
	var ee *registrar.EPPError
	require.ErrorAs(t, err, &ee)
	assert.Equal(t, 2005, ee.Code)
	assert.Equal(t, "domain:transfer/authinfo1", ee.Command)
}

func TestTransferTransitDisconnect(t *testing.T) {
	for _, d := range []bool{true, false} {
		srv, a := newTestAdapter(t)
		f, _, err := sendTransfer(t, srv, a, registrar.DomainTransferRequest{Name: "x.de", Op: "request", Disconnect: d})
		require.NoError(t, err)
		assert.Equal(t, []string{"TRANSIT"}, f["action"])
		assert.Equal(t, []string{strconv.FormatBool(d)}, f["disconnect"], "disconnect=%v", d)
	}
}

func TestTransferChProvFrame(t *testing.T) {
	srv, a := newTestAdapter(t)
	f, res, err := sendTransfer(t, srv, a, registrar.DomainTransferRequest{
		Name: "x.de", Op: "chprov", AuthInfo: "code123",
		Holders: []string{"DENIC-1000002-HOLDER"}, GeneralRequest: "DENIC-1000002-GEN",
		Nameservers: []string{"ns1.example.net"},
		Dnskeys:     []string{"257 3 8 AwEAAbc="},
	})
	require.NoError(t, err)
	assert.Equal(t, "x.de", res.Name)
	assert.Equal(t, []string{"CHPROV"}, f["action"])
	assert.Equal(t, []string{"code123"}, f["authinfo"])
	assert.Equal(t, []string{"DENIC-1000002-HOLDER"}, f["holder"])
	assert.Equal(t, []string{"DENIC-1000002-GEN"}, f["generalrequest"])
	assert.Equal(t, []string{"257 3 8 AwEAAbc="}, f["dnskey"])
	assert.Equal(t, []string{"ns1.example.net"}, f["nserver"])

	// without DNSKEYs the typed query is used
	srv2, a2 := newTestAdapter(t)
	f, _, err = sendTransfer(t, srv2, a2, registrar.DomainTransferRequest{Name: "x.de", Op: "chprov", AuthInfo: "c", Holders: []string{"DENIC-1000002-HOLDER"}})
	require.NoError(t, err)
	assert.Empty(t, f["dnskey"])
	assert.Equal(t, []string{"DENIC-1000002-HOLDER"}, f["holder"])
}

func TestTransferChProvBadHandle(t *testing.T) {
	srv, a := newTestAdapter(t)
	loginAndDrain(t, srv, a)
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: "x.de", Op: "chprov", Holders: []string{"nope"}})
	var ee *registrar.EPPError
	require.ErrorAs(t, err, &ee)
	assert.Equal(t, 2005, ee.Code)
}

func TestTransferUnknownOp(t *testing.T) {
	srv, a := newTestAdapter(t)
	loginAndDrain(t, srv, a)
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: "x.de", Op: "approve"})
	var ee *registrar.EPPError
	require.ErrorAs(t, err, &ee)
	assert.Equal(t, 2101, ee.Code)
	assert.Contains(t, ee.Message, "chprov")
}

func adapterWithAdmin(t *testing.T, adminURL string) (*rri_mock.MockRRIServer, *pkgrri.RRIAdapter) {
	t.Helper()
	srv := rri_mock.NewMockRRIServer(t)
	srv.AddUser("DENIC-1000", "secret")
	host, portStr, err := net.SplitHostPort(srv.Addr())
	require.NoError(t, err)
	port, _ := strconv.Atoi(portStr)
	a, err := pkgrri.NewRRIAdapter(config.RegistrarConfig{Host: host, Port: port, Username: "DENIC-1000", Password: "secret", AdminURL: adminURL},
		pkgrri.WithClientConfig(&gorri.ClientConfig{TLSDialHandler: plainTCPDialer()}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	return srv, a
}

func TestTransferAuthInfo2AdminReadback(t *testing.T) {
	adm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/domains/x.de/authinfo2" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"code":"GENERATED-42","expires":"2026-02-01T00:00:00Z"}`))
	}))
	t.Cleanup(adm.Close)

	srv, a := adapterWithAdmin(t, adm.URL)
	f, res, err := sendTransfer(t, srv, a, registrar.DomainTransferRequest{Name: "x.de", Op: "authinfo2"})
	require.NoError(t, err)
	assert.Equal(t, []string{"CREATE-AUTHINFO2"}, f["action"])
	assert.Equal(t, "GENERATED-42", res.AuthInfo)

	// admin failure is reported
	srv2, a2 := adapterWithAdmin(t, adm.URL)
	_, _, err = sendTransfer(t, srv2, a2, registrar.DomainTransferRequest{Name: "other.de", Op: "authinfo2"})
	require.Error(t, err)

	// no admin URL: AuthInfo stays empty
	srv3, a3 := newTestAdapter(t)
	_, res, err = sendTransfer(t, srv3, a3, registrar.DomainTransferRequest{Name: "x.de", Op: "authinfo2"})
	require.NoError(t, err)
	assert.Empty(t, res.AuthInfo)
}

func TestDenicAdapterDelegatesTransfer(t *testing.T) {
	var _ registrar.Registrar = (*denic.DENICAdapter)(nil)
	srv := rri_mock.NewMockRRIServer(t)
	srv.AddUser("DENIC-1000", "secret")
	host, portStr, _ := net.SplitHostPort(srv.Addr())
	port, _ := strconv.Atoi(portStr)
	d, err := denic.NewDENICAdapter(config.RegistrarConfig{Host: host, Port: port, Username: "DENIC-1000", Password: "secret"},
		pkgrri.WithClientConfig(&gorri.ClientConfig{TLSDialHandler: plainTCPDialer()}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	require.NoError(t, d.Login(context.Background()))
	drainReceived(srv)
	srv.Expect <- []byte("RESULT: success\nSTID: m\n")
	_, err = d.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: "x.de", Op: "chprov", AuthInfo: "c", Holders: []string{"DENIC-1000002-HOLDER"}})
	require.NoError(t, err)
	f := rri_mock.ParseKV(string(<-srv.Received))
	assert.Equal(t, []string{"CHPROV"}, f["action"])
}
