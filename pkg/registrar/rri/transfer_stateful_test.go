//go:build unit

package rri_test

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"testing"
	"time"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	rri_mock "github.com/riftcell/epp-test/pkg/mock/rri"
	"github.com/riftcell/epp-test/pkg/registrar"
	pkgrri "github.com/riftcell/epp-test/pkg/registrar/rri"
	"github.com/riftcell/epp-test/pkg/runner"
)

const (
	regA        = "DENIC-1000001"
	regB        = "DENIC-1000002"
	statefulDom = "stateful-chprov.de"
	holderA     = "DENIC-1000001-HOLDER"
	holderB     = "DENIC-1000002-HOLDER"
)

var statefulNS = []string{"ns1.example.net", "ns2.example.net"}

// statefulAdapter logs a RegAcc in to sim; adminURL (optional) enables the AuthInfo2 readback.
func statefulAdapter(t *testing.T, sim *rri_mock.SimServer, user, adminURL string) *pkgrri.RRIAdapter {
	t.Helper()
	cfg := config.RegistrarConfig{Username: user, Password: "pw", AdminURL: adminURL}
	cfg.Host, cfg.Port = splitAddr(t, sim.Addr())
	a, err := pkgrri.NewRRIAdapter(cfg, pkgrri.WithClientConfig(&gorri.ClientConfig{TLSDialHandler: plainTCPDialer()}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	require.NoError(t, a.Login(context.Background()))
	return a
}

func newStatefulSim(t *testing.T) *rri_mock.SimServer {
	t.Helper()
	return rri_mock.NewSimServer(t, rri_mock.WithAdmin(""), rri_mock.WithPreset("denic-test"),
		rri_mock.WithClockStart(time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)))
}

func mkHolder(t *testing.T, a *pkgrri.RRIAdapter, id string) {
	t.Helper()
	_, err := a.CreateContact(context.Background(), registrar.ContactCreateRequest{
		ID: id, Name: "Max Mustermann", Email: "h@example.de", Street: []string{"Street 1"},
		PostalCode: "12345", City: "Berlin", CountryCode: "DE", Phone: "+49.30123456",
	})
	require.NoError(t, err)
}

func mkDomainA(t *testing.T, a *pkgrri.RRIAdapter) {
	t.Helper()
	mkHolder(t, a, holderA)
	_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{Name: statefulDom, Registrant: holderA, Nameservers: statefulNS})
	require.NoError(t, err)
}

// requireOwner asserts the registry state (admin API) shows RegAcc owner, holder and dnskeys on statefulDom.
func requireOwner(t *testing.T, sim *rri_mock.SimServer, owner, holder string, dnskeys []string) {
	t.Helper()
	raw, err := adminclient.New(sim.AdminURL(), "").State(context.Background(), "")
	require.NoError(t, err)
	var st struct {
		Domains []struct {
			Name    string   `json:"name"`
			RegAcc  string   `json:"regacc"`
			Holders []string `json:"holders"`
			Dnskey  []string `json:"dnskey"`
		} `json:"domains"`
	}
	require.NoError(t, json.Unmarshal(raw, &st))
	for _, d := range st.Domains {
		if d.Name == statefulDom {
			assert.Equal(t, owner, d.RegAcc)
			assert.Equal(t, []string{holder}, d.Holders)
			assert.Equal(t, dnskeys, d.Dnskey)
			return
		}
	}
	t.Fatalf("domain %s not in registry state", statefulDom)
}

func TestStatefulChProvViaAdapter(t *testing.T) {
	sim := newStatefulSim(t)
	a := statefulAdapter(t, sim, regA, "")
	mkDomainA(t, a)

	// AuthInfo1 with explicit expiry, then a scenario-driven AuthInfo2 + CHPROV by the gaining RegAcc.
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "authinfo1", AuthInfo: "seller-code-1", AuthInfoExpire: "2026-01-20"})
	require.NoError(t, err)

	b := statefulAdapter(t, sim, regB, sim.AdminURL())
	runner.RunScenarioWithOptions(t, "../../../scenarios/conformance/denic_rri_stateful.yaml", b, runner.Options{NoRunIDPrefix: true})

	requireOwner(t, sim, regB, holderB, nil)
}

func TestStatefulChProvWithAuthInfo1(t *testing.T) {
	sim := newStatefulSim(t)
	a := statefulAdapter(t, sim, regA, "")
	mkDomainA(t, a)
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "authinfo1", AuthInfo: "seller-code-1", AuthInfoExpire: "2026-01-20"})
	require.NoError(t, err)

	b := statefulAdapter(t, sim, regB, "")
	mkHolder(t, b, holderB)
	_, err = b.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "chprov", AuthInfo: "wrong", Holders: []string{holderB}, Nameservers: statefulNS})
	require.Error(t, err, "wrong AuthInfo1 must be rejected")
	_, err = b.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "chprov", AuthInfo: "seller-code-1", Holders: []string{holderB}, Nameservers: statefulNS})
	require.NoError(t, err)
	requireOwner(t, sim, regB, holderB, nil)

	// Expired AuthInfo1 is no longer accepted.
	sim2 := newStatefulSim(t)
	a2 := statefulAdapter(t, sim2, regA, "")
	mkDomainA(t, a2)
	_, err = a2.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "authinfo1", AuthInfo: "seller-code-1", AuthInfoExpire: "2026-01-12"})
	require.NoError(t, err)
	_, err = sim2.Advance(5 * 24 * time.Hour)
	require.NoError(t, err)
	b2 := statefulAdapter(t, sim2, regB, "")
	mkHolder(t, b2, holderB)
	_, err = b2.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "chprov", AuthInfo: "seller-code-1", Holders: []string{holderB}, Nameservers: statefulNS})
	require.Error(t, err)
}

func TestStatefulTransitTakeover(t *testing.T) {
	sim := newStatefulSim(t)
	a := statefulAdapter(t, sim, regA, "")
	mkDomainA(t, a)

	// TRANSIT with disconnect moves the domain to DENIC administration; B takes it over via AuthInfo2 + CHPROV.
	_, err := a.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "request", Disconnect: true})
	require.NoError(t, err)

	b := statefulAdapter(t, sim, regB, sim.AdminURL())
	mkHolder(t, b, holderB)
	res, err := b.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "authinfo2"})
	require.NoError(t, err)
	require.NotEmpty(t, res.AuthInfo)
	_, err = b.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "chprov", AuthInfo: res.AuthInfo, Holders: []string{holderB}, Nameservers: statefulNS})
	require.NoError(t, err)
	requireOwner(t, sim, regB, holderB, nil)
}

func TestStatefulChProvDnskey(t *testing.T) {
	sim := newStatefulSim(t)
	a := statefulAdapter(t, sim, regA, "")
	mkDomainA(t, a)

	b := statefulAdapter(t, sim, regB, sim.AdminURL())
	mkHolder(t, b, holderB)
	res, err := b.TransferDomain(context.Background(), registrar.DomainTransferRequest{Name: statefulDom, Op: "authinfo2"})
	require.NoError(t, err)

	_, err = b.TransferDomain(context.Background(), registrar.DomainTransferRequest{
		Name: statefulDom, Op: "chprov", AuthInfo: res.AuthInfo, Holders: []string{holderB}, Nameservers: statefulNS,
		Dnskeys: []string{"257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"},
	})
	require.NoError(t, err)
	requireOwner(t, sim, regB, holderB, []string{"257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"})
}

func splitAddr(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	return host, port
}
