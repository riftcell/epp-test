//go:build unit

package epp_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

type adapterAPI = *epp.GenericEPPAdapter

// commandFrame returns the first received frame that is not the session
// login frame, i.e. the frame produced by the adapter method under test.
func commandFrame(t *testing.T, srvFrames <-chan []byte) []byte {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case f := <-srvFrames:
			if command.Parse(f).Name == "login" {
				continue
			}
			return f
		case <-deadline:
			t.Fatal("timeout waiting for adapter command frame")
			return nil
		}
	}
}

// TestAdapterFramesAreRFC5730 proves that every object command the adapter
// emits has the RFC 5730 <epp:OP><OBJ:OP> shape and is classified by the
// simulator's command parser without falling back to legacy dispatch.
func TestAdapterFramesAreRFC5730(t *testing.T) {
	rows := []struct {
		want string
		resp []byte
		call func(a adapterAPI) error
	}{
		{"domain:check", domainCheckNotAvailableXML, func(a adapterAPI) error { _, err := a.CheckDomain(context.Background(), "taken.com"); return err }},
		{"domain:create", successXML, func(a adapterAPI) error {
			_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{Name: "example.com", Registrant: "JDOE-1", AuthInfo: "secret123", Period: 1})
			return err
		}},
		{"domain:info", domainInfoResponseXML, func(a adapterAPI) error { _, err := a.InfoDomain(context.Background(), "example.com"); return err }},
		{"domain:update", successXML, func(a adapterAPI) error {
			_, err := a.UpdateDomain(context.Background(), registrar.DomainUpdateRequest{Name: "example.com", AddNameservers: []string{"ns3.example.com"}})
			return err
		}},
		{"domain:delete", successXML, func(a adapterAPI) error { return a.DeleteDomain(context.Background(), "example.com") }},
		{"domain:renew", successXML, func(a adapterAPI) error { _, err := a.RenewDomain(context.Background(), "example.com", 1); return err }},
		{"contact:check", successXML, func(a adapterAPI) error { _, err := a.CheckContact(context.Background(), "JDOE-1"); return err }},
		{"contact:create", successXML, func(a adapterAPI) error {
			_, err := a.CreateContact(context.Background(), registrar.ContactCreateRequest{ID: "JDOE-1", Name: "John Doe", Email: "jdoe@example.com", Street: []string{"123 Main St"}, City: "Vienna", CountryCode: "AT", AuthInfo: "secret"})
			return err
		}},
		{"contact:info", contactInfoResponseXML, func(a adapterAPI) error { _, err := a.InfoContact(context.Background(), "JDOE-1"); return err }},
		{"contact:update", successXML, func(a adapterAPI) error {
			_, err := a.UpdateContact(context.Background(), registrar.ContactUpdateRequest{ID: "JDOE-1", Email: "new@example.com"})
			return err
		}},
		{"contact:delete", successXML, func(a adapterAPI) error { return a.DeleteContact(context.Background(), "JDOE-1") }},
		{"host:check", successXML, func(a adapterAPI) error { _, err := a.CheckHost(context.Background(), "ns1.example.com"); return err }},
		{"host:create", successXML, func(a adapterAPI) error {
			_, err := a.CreateHost(context.Background(), registrar.HostCreateRequest{Name: "ns1.example.com", Addrs: []string{"93.184.216.34"}})
			return err
		}},
		{"host:info", hostInfoResponseXML, func(a adapterAPI) error { _, err := a.InfoHost(context.Background(), "ns1.example.com"); return err }},
		{"host:update", successXML, func(a adapterAPI) error {
			_, err := a.UpdateHost(context.Background(), registrar.HostUpdateRequest{Name: "ns1.example.com", AddAddrs: []string{"1.2.3.4"}})
			return err
		}},
		{"host:delete", successXML, func(a adapterAPI) error { return a.DeleteHost(context.Background(), "ns1.example.com") }},
	}
	for _, r := range rows {
		t.Run(r.want, func(t *testing.T) {
			adapter, srv := newAdapter(t)
			scriptLogin(t, srv, adapter)
			srv.Expect <- r.resp
			require.NoError(t, r.call(adapter))
			frame := commandFrame(t, srv.Received)
			res := command.Parse(frame)
			assert.Equal(t, r.want, res.Name, string(frame))
			assert.False(t, res.Legacy, string(frame))
			assert.False(t, res.Malformed, string(frame))
		})
	}
}

func exDateResp(inner string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response>
<result code="1000"><msg>ok</msg></result>
<resData>` + inner + `</resData>
<trID><clTRID>x</clTRID><svTRID>y</svTRID></trID></response></epp>`)
}

// TestRenewSendsCurExpDate verifies the adapter learns exDate from
// create/info/renew responses and echoes it as <domain:curExpDate>.
func TestRenewSendsCurExpDate(t *testing.T) {
	const ns = ` xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"`
	infoResp := exDateResp(`<domain:infData` + ns + `><domain:name>a.example</domain:name><domain:roid>R-1</domain:roid><domain:registrant>R</domain:registrant><domain:exDate>2027-03-04T10:00:00Z</domain:exDate></domain:infData>`)
	creResp := exDateResp(`<domain:creData` + ns + `><domain:name>a.example</domain:name><domain:crDate>2026-01-01T00:00:00.0Z</domain:crDate><domain:exDate>2027-01-01T00:00:00.0Z</domain:exDate></domain:creData>`)
	renResp := exDateResp(`<domain:renData` + ns + `><domain:name>a.example</domain:name><domain:exDate>2028-01-01T00:00:00Z</domain:exDate></domain:renData>`)

	t.Run("from info", func(t *testing.T) {
		adapter, srv := newAdapter(t)
		scriptLogin(t, srv, adapter)
		srv.Expect <- infoResp
		_, err := adapter.InfoDomain(context.Background(), "a.example")
		require.NoError(t, err)
		commandFrame(t, srv.Received)
		srv.Expect <- successXML
		_, err = adapter.RenewDomain(context.Background(), "a.example", 1)
		require.NoError(t, err)
		assert.Contains(t, string(commandFrame(t, srv.Received)), "<domain:curExpDate>2027-03-04</domain:curExpDate>")
	})

	t.Run("from create", func(t *testing.T) {
		adapter, srv := newAdapter(t)
		scriptLogin(t, srv, adapter)
		srv.Expect <- creResp
		_, err := adapter.CreateDomain(context.Background(), registrar.DomainCreateRequest{Name: "a.example", Registrant: "R", AuthInfo: "secret123", Period: 1})
		require.NoError(t, err)
		commandFrame(t, srv.Received)
		srv.Expect <- successXML
		_, err = adapter.RenewDomain(context.Background(), "a.example", 1)
		require.NoError(t, err)
		assert.Contains(t, string(commandFrame(t, srv.Received)), "<domain:curExpDate>2027-01-01</domain:curExpDate>")
	})

	t.Run("from renew chain", func(t *testing.T) {
		adapter, srv := newAdapter(t)
		scriptLogin(t, srv, adapter)
		srv.Expect <- creResp
		_, err := adapter.CreateDomain(context.Background(), registrar.DomainCreateRequest{Name: "a.example", Registrant: "R", AuthInfo: "secret123", Period: 1})
		require.NoError(t, err)
		commandFrame(t, srv.Received)
		srv.Expect <- renResp
		_, err = adapter.RenewDomain(context.Background(), "a.example", 1)
		require.NoError(t, err)
		commandFrame(t, srv.Received)
		srv.Expect <- successXML
		_, err = adapter.RenewDomain(context.Background(), "a.example", 1)
		require.NoError(t, err)
		assert.Contains(t, string(commandFrame(t, srv.Received)), "<domain:curExpDate>2028-01-01</domain:curExpDate>")
	})

	t.Run("never observed", func(t *testing.T) {
		adapter, srv := newAdapter(t)
		scriptLogin(t, srv, adapter)
		srv.Expect <- successXML
		_, err := adapter.RenewDomain(context.Background(), "a.example", 1)
		require.NoError(t, err)
		assert.NotContains(t, string(commandFrame(t, srv.Received)), "curExpDate")
	})

	t.Run("delete forgets", func(t *testing.T) {
		adapter, srv := newAdapter(t)
		scriptLogin(t, srv, adapter)
		srv.Expect <- infoResp
		_, err := adapter.InfoDomain(context.Background(), "a.example")
		require.NoError(t, err)
		commandFrame(t, srv.Received)
		srv.Expect <- successXML
		require.NoError(t, adapter.DeleteDomain(context.Background(), "a.example"))
		commandFrame(t, srv.Received)
		srv.Expect <- successXML
		_, err = adapter.RenewDomain(context.Background(), "a.example", 1)
		require.NoError(t, err)
		assert.NotContains(t, string(commandFrame(t, srv.Received)), "curExpDate")
	})
}
