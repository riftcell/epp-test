//go:build unit

package epp_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/registrar"
)

var testDS = registrar.DSData{KeyTag: 12345, Alg: 13, DigestType: 2, Digest: "49FD46E6C4B45C55D4AC"}

func secAdapter(t *testing.T) (adapterAPI, <-chan []byte) {
	t.Helper()
	a, srv, _ := newExtAdapter(t, []string{registrar.SecDNSNS}, greetingWith(registrar.SecDNSNS))
	srv.Expect <- successXML
	return a, srv.Received
}

func TestCreateDomain_SecDNS(t *testing.T) {
	a, frames := secAdapter(t)
	_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{
		Name: "example.com", Registrant: "R", AuthInfo: "secret123", Period: 1,
		SecDNS: &registrar.SecDNSCreate{DS: []registrar.DSData{testDS}, MaxSigLife: 604800},
	})
	require.NoError(t, err)
	f := string(commandFrame(t, frames))
	assert.Equal(t, "domain:create", command.Parse([]byte(f)).Name)
	assert.Equal(t, 1, strings.Count(f, "<epp:extension>"))
	assert.Contains(t, f, "<secDNS:create")
	assert.Contains(t, f, "<secDNS:maxSigLife>604800</secDNS:maxSigLife>")
	assert.Contains(t, f, "<secDNS:keyTag>12345</secDNS:keyTag>")
}

func TestCreateDomain_SecDNSAfterHook(t *testing.T) {
	a, frames := secAdapter(t)
	a.OnBuildDomainCreate = func(_ registrar.DomainCreateRequest, enc *nbioxml.Encoder) {
		start := nbioxml.StartElement{Name: nbioxml.Name{Space: "urn:example:x", Local: "x:hook"}}
		_ = enc.EncodeToken(start)
		_ = enc.EncodeToken(start.End())
	}
	_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{
		Name: "example.com", Registrant: "R", AuthInfo: "secret123",
		SecDNS: &registrar.SecDNSCreate{DS: []registrar.DSData{testDS}},
	})
	require.NoError(t, err)
	f := string(commandFrame(t, frames))
	assert.Equal(t, 1, strings.Count(f, "<epp:extension>"))
	h, s := strings.Index(f, "x:hook"), strings.Index(f, "<secDNS:create")
	assert.True(t, h > 0 && s > h, "hook output must precede secDNS:create: %s", f)
}

func TestSecDNS_FailFastWhenNotNegotiated(t *testing.T) {
	a, srv := newAdapter(t)
	scriptLogin(t, srv, a)

	for name, call := range map[string]func() error{
		"create": func() error {
			_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{
				Name: "example.com", Registrant: "R", AuthInfo: "secret123",
				SecDNS: &registrar.SecDNSCreate{DS: []registrar.DSData{testDS}},
			})
			return err
		},
		"update": func() error {
			_, err := a.UpdateSecDNS(context.Background(), registrar.SecDNSUpdate{Name: "example.com", RemAll: true})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Error(t, err)
			assert.True(t, errors.Is(err, registrar.ErrUnsupported))
			assert.Contains(t, err.Error(), "urn:ietf:params:xml:ns:secDNS-1.1")
			assert.Contains(t, err.Error(), "extensions:")
		})
	}
	// Only the login frame may have reached the server: no command, no second login.
	n := 0
	deadline := time.After(300 * time.Millisecond)
loop:
	for {
		select {
		case f := <-srv.Received:
			if command.Parse(f).Name != "login" {
				t.Errorf("unexpected command frame: %s", f)
			}
			n++
		case <-deadline:
			break loop
		}
	}
	assert.Equal(t, 1, n, "exactly the initial login frame, no reconnect")
}

func TestSecDNS_InvalidDSBeforeAnyFrame(t *testing.T) {
	a, frames := secAdapter(t)
	bad := registrar.DSData{KeyTag: 1, Alg: 8, DigestType: 2, Digest: "zz"}
	_, err := a.CreateDomain(context.Background(), registrar.DomainCreateRequest{
		Name: "example.com", Registrant: "R", AuthInfo: "secret123",
		SecDNS: &registrar.SecDNSCreate{DS: []registrar.DSData{bad}},
	})
	var ee *registrar.EPPError
	require.True(t, errors.As(err, &ee))
	assert.Equal(t, 2005, ee.Code)
	_, err = a.UpdateSecDNS(context.Background(), registrar.SecDNSUpdate{Name: "example.com", Add: []registrar.DSData{bad}})
	require.True(t, errors.As(err, &ee))
	assert.Equal(t, 2005, ee.Code)
	select {
	case f := <-frames:
		t.Fatalf("unexpected frame %s", f)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestUpdateSecDNS_Frames(t *testing.T) {
	cases := []struct {
		name string
		req  registrar.SecDNSUpdate
		want []string
		not  []string
	}{
		{"add urgent", registrar.SecDNSUpdate{Name: "example.com", Add: []registrar.DSData{testDS}, Urgent: true},
			[]string{`urgent="true"`, "<secDNS:add>", "<secDNS:digest>49FD46E6C4B45C55D4AC</secDNS:digest>"}, nil},
		{"rem all", registrar.SecDNSUpdate{Name: "example.com", RemAll: true},
			[]string{"<secDNS:rem><secDNS:all>true</secDNS:all></secDNS:rem>"}, []string{"urgent"}},
		{"chg", registrar.SecDNSUpdate{Name: "example.com", Rem: []registrar.DSData{testDS}, MaxSigLife: 300},
			[]string{"<secDNS:rem>", "<secDNS:chg><secDNS:maxSigLife>300</secDNS:maxSigLife></secDNS:chg>"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, frames := secAdapter(t)
			res, err := a.UpdateSecDNS(context.Background(), c.req)
			require.NoError(t, err)
			assert.Equal(t, "example.com", res.Name)
			f := string(commandFrame(t, frames))
			assert.Equal(t, "domain:update", command.Parse([]byte(f)).Name)
			assert.Equal(t, 1, strings.Count(f, "<epp:extension>"))
			assert.Contains(t, f, "<domain:name>example.com</domain:name></domain:update>")
			for _, w := range c.want {
				assert.Contains(t, f, w)
			}
			for _, w := range c.not {
				assert.NotContains(t, f, w)
			}
		})
	}
}

func infoWithExt(ext string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response>
<result code="1000"><msg>ok</msg></result>
<resData><domain:infData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:roid>R-1</domain:roid><domain:registrant>R</domain:registrant></domain:infData></resData>` + ext + `
<trID><clTRID>x</clTRID><svTRID>y</svTRID></trID></response></epp>`)
}

func TestInfoDomain_ReadsSecDNSAndRGP(t *testing.T) {
	ext := `<extension>
<secDNS:infData xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1"><secDNS:maxSigLife>604800</secDNS:maxSigLife><secDNS:dsData><secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>13</secDNS:alg><secDNS:digestType>2</secDNS:digestType><secDNS:digest>49FD46E6C4B45C55D4AC</secDNS:digest></secDNS:dsData></secDNS:infData>
<rgp:infData xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><rgp:rgpStatus s="redemptionPeriod"/></rgp:infData>
</extension>`
	a, srv := newAdapter(t)
	scriptLogin(t, srv, a)
	srv.Expect <- infoWithExt(ext)
	res, err := a.InfoDomain(context.Background(), "example.com")
	require.NoError(t, err)
	require.NotNil(t, res.SecDNS)
	assert.Equal(t, 604800, res.SecDNS.MaxSigLife)
	assert.Equal(t, []registrar.DSData{testDS}, res.SecDNS.DS)
	assert.Equal(t, []string{"redemptionPeriod"}, res.RGPStatus)
}

func TestInfoDomain_NoExtension(t *testing.T) {
	a, srv := newAdapter(t)
	scriptLogin(t, srv, a)
	srv.Expect <- infoWithExt("")
	res, err := a.InfoDomain(context.Background(), "example.com")
	require.NoError(t, err)
	assert.Nil(t, res.SecDNS)
	assert.Empty(t, res.RGPStatus)
}

// Pitfall 6: prefix declared on the epp root (above the extension wrapper).
func TestInfoDomain_RootDeclaredNamespace(t *testing.T) {
	body := `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0" xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><response>
<result code="1000"><msg>ok</msg></result>
<resData><domain:infData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:roid>R-1</domain:roid><domain:registrant>R</domain:registrant></domain:infData></resData>
<extension><rgp:infData><rgp:rgpStatus s="pendingDelete"/></rgp:infData></extension>
<trID><clTRID>x</clTRID><svTRID>y</svTRID></trID></response></epp>`
	a, srv := newAdapter(t)
	scriptLogin(t, srv, a)
	srv.Expect <- []byte(body)
	res, err := a.InfoDomain(context.Background(), "example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"pendingDelete"}, res.RGPStatus)
}
