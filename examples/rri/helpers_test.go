//go:build unit

package rri_test

import (
	"encoding/json"

	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"net"
	"strconv"
	"testing"
	"time"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
	"github.com/riftcell/epp-test/pkg/registrar"
	pkgrri "github.com/riftcell/epp-test/pkg/registrar/rri"
)

const (
	owner  = "DENIC-1000001"
	gainer = "DENIC-1000002"
	domain = "sample-transfer.de"
)

var (
	nameservers = []string{"ns1.example.net", "ns2.example.net"}
	clockStart  = time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
)

func plainDial(network, addr string, _ *tls.Config) (gorri.TLSConnection, error) {
	return net.Dial(network, addr)
}

// startSim starts a stateful RRI simulator with the admin API and a fixed virtual clock.
func startSim(t *testing.T, preset string) *rrimock.SimServer {
	t.Helper()
	return rrimock.NewSimServer(t, rrimock.WithAdmin(""), rrimock.WithPreset(preset), rrimock.WithClockStart(clockStart))
}

// adapterFor logs RegAcc user in through the repo RRI adapter. adminURL enables the AuthInfo2 readback.
func adapterFor(t *testing.T, sim *rrimock.SimServer, user, adminURL string) *pkgrri.RRIAdapter {
	t.Helper()
	host, portStr, err := net.SplitHostPort(sim.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	cfg := config.RegistrarConfig{Username: user, Password: "pw", AdminURL: adminURL, Host: host, Port: port}
	a, err := pkgrri.NewRRIAdapter(cfg, pkgrri.WithClientConfig(&gorri.ClientConfig{TLSDialHandler: plainDial}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	require.NoError(t, a.Login(context.Background()))
	return a
}

// rawClient logs RegAcc user in with go-rriclient directly (INFO and QUEUE-READ).
func rawClient(t *testing.T, sim *rrimock.SimServer, user string) *gorri.Client {
	t.Helper()
	c, err := gorri.NewClient(sim.Addr(), &gorri.ClientConfig{TLSDialHandler: plainDial})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	h := md5.Sum([]byte("pw"))
	require.NoError(t, c.Login(user, hex.EncodeToString(h[:])))
	return c
}

func holderOf(user string) string { return user + "-HOLDER" }

func mkHolder(t *testing.T, a *pkgrri.RRIAdapter, user string) {
	t.Helper()
	_, err := a.CreateContact(context.Background(), registrar.ContactCreateRequest{
		ID: holderOf(user), Name: "Max Mustermann", Email: "h@example.de", Street: []string{"Street 1"},
		PostalCode: "12345", City: "Berlin", CountryCode: "DE", Phone: "+49.30123456",
	})
	require.NoError(t, err)
}

// ownerWithDomain starts the owner session and creates its holder and the domain.
func ownerWithDomain(t *testing.T, sim *rrimock.SimServer) *pkgrri.RRIAdapter {
	t.Helper()
	a := adapterFor(t, sim, owner, "")
	mkHolder(t, a, owner)
	_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{Name: domain, Registrant: holderOf(owner), Nameservers: nameservers})
	require.NoError(t, err)
	return a
}

func chprovReq(code string, extra ...string) registrar.DomainTransferRequest {
	return registrar.DomainTransferRequest{
		Name: domain, Op: "chprov", AuthInfo: code, Holders: []string{holderOf(gainer)},
		Nameservers: nameservers, Dnskeys: extra,
	}
}

// queueRead reads the oldest queue message of msgType for the session c.
func queueRead(t *testing.T, c *gorri.Client, msgType string) *gorri.Response {
	t.Helper()
	r, err := c.SendQuery(gorri.NewQueueReadQuery(msgType))
	require.NoError(t, err)
	require.True(t, r.IsSuccessful(), r.String())
	return r
}

func newInfo(name string) *gorri.Query { return gorri.NewInfoDomainQuery(name) }

// requireRegAcc asserts through the admin state API that domain is sponsored by user and returns its DNSKEYs.
func requireRegAcc(t *testing.T, sim *rrimock.SimServer, user string) []string {
	t.Helper()
	raw, err := adminclient.New(sim.AdminURL(), "").State(context.Background(), "")
	require.NoError(t, err)
	var st struct {
		Domains []struct {
			Name   string   `json:"name"`
			RegAcc string   `json:"regacc"`
			Dnskey []string `json:"dnskey"`
		} `json:"domains"`
	}
	require.NoError(t, json.Unmarshal(raw, &st))
	for _, d := range st.Domains {
		if d.Name == domain {
			require.Equal(t, user, d.RegAcc)
			return d.Dnskey
		}
	}
	t.Fatalf("domain %s not in registry state", domain)
	return nil
}
