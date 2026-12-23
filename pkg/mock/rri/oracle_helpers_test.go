//go:build unit

package rri_test

import (
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"net"
	"strconv"
	"testing"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/require"

	rrimock "github.com/riftcell/epp-test/pkg/mock/rri"
)

// The oracle tests drive the official go-rriclient directly (not the repo adapter) against NewSimServer.

var okNS = []string{"ns1.example.net", "ns2.example.net"}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func plainDial(network, addr string, _ *tls.Config) (gorri.TLSConnection, error) {
	return net.Dial(network, addr)
}

// regAccName returns the login user for a numeric RegAcc id.
func regAccName(id int) string { return "DENIC-" + strconv.Itoa(id) }

// newClient returns a logged-in go-rriclient client for RegAcc regAcc, closed on cleanup.
func newClient(t *testing.T, srv *rrimock.SimServer, regAcc int) *gorri.Client {
	t.Helper()
	c, err := gorri.NewClient(srv.Addr(), &gorri.ClientConfig{TLSDialHandler: plainDial})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.Login(regAccName(regAcc), md5hex("pw")))
	return c
}

func send(t *testing.T, c *gorri.Client, q *gorri.Query) *gorri.Response {
	t.Helper()
	r, err := c.SendQuery(q)
	require.NoError(t, err)
	require.NotNil(t, r)
	return r
}

// msgIDs lists the ids of all INFO, WARNING and ERROR messages of a response.
func msgIDs(r *gorri.Response) []int64 {
	var ids []int64
	for _, l := range [][]gorri.BusinessMessage{r.InfoMessages(), r.WarningMessages(), r.ErrorMessages()} {
		for _, m := range l {
			ids = append(ids, m.ID())
		}
	}
	return ids
}

func requireOK(t *testing.T, r *gorri.Response) {
	t.Helper()
	require.True(t, r.IsSuccessful(), "response: %s", r.String())
}

func requireFail(t *testing.T, r *gorri.Response, id int64) {
	t.Helper()
	require.False(t, r.IsSuccessful(), "response: %s", r.String())
	require.Contains(t, msgIDs(r), id, "response: %s", r.String())
}

func mkContact(t *testing.T, c *gorri.Client, regAcc int, code string, typ gorri.ContactType) gorri.DenicHandle {
	t.Helper()
	h := gorri.NewDenicHandle(regAcc, code)
	d := gorri.ContactData{Type: typ}
	if typ != gorri.ContactTypeRequest {
		d = gorri.ContactData{Type: typ, Name: "Max Mustermann", Address: "Street 1", PostalCode: "12345",
			City: "Berlin", CountryCode: "DE", EMail: []string{"test@example.de"}}
	} else {
		d.EMail = []string{"test@example.de"}
	}
	requireOK(t, send(t, c, gorri.NewCreateContactQuery(h, d)))
	return h
}

func createDomain(t *testing.T, c *gorri.Client, name string, holder gorri.DenicHandle, ns []string) *gorri.Response {
	t.Helper()
	return send(t, c, gorri.NewCreateDomainQuery(name, gorri.DomainData{HolderHandles: []gorri.DenicHandle{holder}, NameServers: ns}))
}

func domainStatus(t *testing.T, c *gorri.Client, name string) string {
	t.Helper()
	r := send(t, c, gorri.NewCheckDomainQuery(name))
	requireOK(t, r)
	return r.FirstField("Status")
}
