//go:build unit

package epp_test

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/epp"
)

const simSeed = `
contacts:
  - id: con1
    clID: u
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max Mustermann
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: a.example
    clID: u
    registrant: con1
    authInfo: s3cretAuth
`

const eppOpen = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>`

func eppClose(cl string) string { return `<clTRID>` + cl + `</clTRID></command></epp>` }

// simClient is a raw mTLS client speaking RFC 5730 frames.
type simClient struct {
	t    *testing.T
	conn *tls.Conn
}

func dialSim(t *testing.T, addr string, srv interface{}) *simClient {
	t.Helper()
	var cfg *tls.Config
	switch s := srv.(type) {
	case *epp.SimServer:
		cert, err := epp.GenerateClientCert(s.CAKey, s.CACert)
		require.NoError(t, err)
		cfg = &tls.Config{Certificates: []tls.Certificate{cert}, RootCAs: s.ClientPool, ServerName: "127.0.0.1"}
	case *epp.MockEPPServer:
		cert, err := epp.GenerateClientCert(s.CAKey, s.CACert)
		require.NoError(t, err)
		cfg = &tls.Config{Certificates: []tls.Certificate{cert}, RootCAs: s.ClientPool, ServerName: "127.0.0.1"}
	default:
		t.Fatalf("unsupported server %T", srv)
	}
	conn, err := tls.Dial("tcp", addr, cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	return &simClient{t: t, conn: conn}
}

func (c *simClient) send(xml string) (string, error) {
	if err := epp.WriteFrame(c.conn, []byte(xml)); err != nil {
		return "", err
	}
	b, err := epp.ReadFrame(c.conn)
	return string(b), err
}

func (c *simClient) mustSend(xml string) string {
	c.t.Helper()
	r, err := c.send(xml)
	require.NoError(c.t, err)
	return r
}

func (c *simClient) greeting() {
	c.t.Helper()
	b, err := epp.ReadFrame(c.conn)
	require.NoError(c.t, err)
	require.Contains(c.t, string(b), "greeting")
}

func (c *simClient) login() {
	c.t.Helper()
	c.greeting()
	r := c.mustSend(eppOpen + `<login><clID>u</clID><pw>p</pw><options><version>1.0</version><lang>en</lang></options>` +
		`<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login>` + eppClose("l1"))
	require.Contains(c.t, r, `code="1000"`)
}

func (c *simClient) domainInfo(name string) string {
	c.t.Helper()
	return c.mustSend(eppOpen + `<info><domain:info xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` +
		name + `</domain:name></domain:info></info>` + eppClose("i1"))
}

func (c *simClient) domainCheck(name string) string {
	c.t.Helper()
	return c.mustSend(eppOpen + `<check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` +
		name + `</domain:name></domain:check></check>` + eppClose("c1"))
}

func TestSimServerSeedAndInfo(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	r := c.domainInfo("a.example")
	assert.Contains(t, r, `code="1000"`)
	assert.Contains(t, r, "a.example")
}

func TestSimServerResetRestoresSeed(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	r := c.mustSend(eppOpen + `<create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>new.example</domain:name>` +
		`<domain:period unit="y">1</domain:period><domain:registrant>con1</domain:registrant>` +
		`<domain:authInfo><domain:pw>abc123XYZ</domain:pw></domain:authInfo></domain:create></create>` + eppClose("cr1"))
	require.Contains(t, r, `code="1000"`)
	require.Contains(t, c.domainInfo("new.example"), `code="1000"`)

	require.NoError(t, sim.Reset())
	_, err := c.send(eppOpen + `<logout/>` + eppClose("x"))
	assert.Error(t, err, "old connection must be closed by Reset")

	c2 := dialSim(t, sim.Addr(), sim)
	c2.login()
	assert.Contains(t, c2.domainInfo("new.example"), `code="2303"`)
	assert.Contains(t, c2.domainInfo("a.example"), `code="1000"`)
}

func TestSimServerClock(t *testing.T) {
	sim := epp.NewSimServer(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	assert.True(t, sim.Now().Equal(start))

	got, err := sim.AdvanceBy("+1y")
	require.NoError(t, err)
	assert.True(t, got.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), got.String())

	june := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	got, err = sim.SetClock(june)
	require.NoError(t, err)
	assert.True(t, got.Equal(june))

	_, err = sim.Advance(-time.Second)
	assert.Error(t, err)

	require.NoError(t, sim.Reset())
	assert.True(t, sim.Now().Equal(start))
}

func TestSimServerEnqueueAndState(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	msg, err := sim.Enqueue("u", "hello")
	require.NoError(t, err)
	assert.Equal(t, "1", msg.ID)

	c := dialSim(t, sim.Addr(), sim)
	c.login()
	r := c.mustSend(eppOpen + `<poll op="req"/>` + eppClose("p1"))
	assert.Contains(t, r, `code="1301"`)
	assert.Contains(t, r, "hello")

	st, err := sim.State("")
	require.NoError(t, err)
	require.Len(t, st.Domains, 1)
	assert.Equal(t, "a.example", st.Domains[0].Name)
	assert.Equal(t, "********", st.Domains[0].AuthInfo)
}

func TestSimServerEnqueueMessage(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	_, err := sim.EnqueueMessage(epp.MessageSpec{Registrar: "u", Msg: "bad", Ext: "<a:b/>"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid message XML")

	_, err = sim.EnqueueMessage(epp.MessageSpec{Registrar: "u", Msg: "hello",
		Ext: `<x:note xmlns:x="urn:example:note">hi</x:note>`})
	require.NoError(t, err)
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	r := c.mustSend(eppOpen + `<poll op="req"/>` + eppClose("p1"))
	assert.Contains(t, r, `urn:example:note`)
}

func TestSimServerLockSuspend(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	require.NoError(t, sim.LockDomain("", "a.example"))
	err := sim.LockDomain("", "a.example")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already")
	require.NoError(t, sim.UnlockDomain("", "a.example"))
	require.NoError(t, sim.SuspendDomain("", "a.example"))
	require.NoError(t, sim.ReinstateDomain("", "a.example"))
	assert.Error(t, sim.LockDomain("", "missing.example"))
}

func TestSimServerPendingNothing(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	err := sim.ApprovePending("", "a.example")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no pending action")
	assert.Error(t, sim.DenyPending("", "a.example"))
}

func TestSimServerCleanupContacts(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed+`  - name: b.example
    clID: u
    registrant: con1
    authInfo: s3cretAuth
`)))
	got, err := sim.CleanupContacts("")
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.NotNil(t, got)
}

// failT is a testing.TB stand-in whose Fatal records the message and stops the goroutine.
type failT struct {
	msg      string
	cleanups []func()
}

func (f *failT) Helper()           {}
func (f *failT) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }
func (f *failT) Fatal(args ...any) {
	f.msg = fmt.Sprint(args...)
	runtime.Goexit()
}

func TestSimServerBadSeedFails(t *testing.T) {
	ft := &failT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		epp.NewSimServer(ft, epp.WithSeedYAML([]byte("domains:\n  - name: x.example\n    clID: u\n    registrant: missing\n")))
	}()
	<-done
	assert.Contains(t, ft.msg, "registrant")
	for _, fn := range ft.cleanups {
		fn()
	}
}

func TestSimServerAlongsideMockEPPServer(t *testing.T) {
	mock := epp.NewMockEPPServer(t)
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	assert.NotEqual(t, mock.Addr(), sim.Addr())

	scripted := []byte(`<?xml version="1.0"?><epp><greeting/></epp>`)
	mock.Expect <- scripted
	mc := dialSim(t, mock.Addr(), mock)
	require.NoError(t, epp.WriteFrame(mc.conn, []byte(`<epp/>`)))
	b, err := epp.ReadFrame(mc.conn)
	require.NoError(t, err)
	assert.Equal(t, scripted, b)

	c := dialSim(t, sim.Addr(), sim)
	c.login()
	r := c.domainCheck("a.example")
	assert.Contains(t, r, `code="1000"`)
	assert.Contains(t, r, `avail="0"`)
}

func TestSimServerAdmin(t *testing.T) {
	buf := make([]byte, 16)
	_, err := rand.Read(buf)
	require.NoError(t, err)
	token := hex.EncodeToString(buf)

	sim := epp.NewSimServer(t, epp.WithAdmin(token))
	base := sim.AdminURL()
	require.True(t, strings.HasPrefix(base, "http://127.0.0.1:"), base)

	client := &http.Client{Timeout: 5 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	do := func(method, path, auth string) int {
		req, err := http.NewRequestWithContext(context.Background(), method, base+path, http.NoBody)
		require.NoError(t, err)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	assert.Equal(t, http.StatusOK, do("GET", "/healthz", ""))
	assert.Equal(t, http.StatusUnauthorized, do("POST", "/clock/advance?by=%2B1h", ""))
	assert.Equal(t, http.StatusOK, do("POST", "/clock/advance?by=%2B1h", token))
	assert.True(t, sim.Now().Equal(time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)), sim.Now().String())
}

func dsUpdate(name string, tags ...string) string {
	var b strings.Builder
	for _, tag := range tags {
		b.WriteString(`<secDNS:dsData><secDNS:keyTag>` + tag + `</secDNS:keyTag><secDNS:alg>13</secDNS:alg>` +
			`<secDNS:digestType>2</secDNS:digestType><secDNS:digest>` + strings.Repeat("AB", 32) + `</secDNS:digest></secDNS:dsData>`)
	}
	return eppOpen + `<update><domain:update xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` + name +
		`</domain:name></domain:update></update><extension><secDNS:update xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1">` +
		`<secDNS:add>` + b.String() + `</secDNS:add></secDNS:update></extension>` + eppClose("u1")
}

func domainDelete(name string) string {
	return eppOpen + `<delete><domain:delete xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` + name +
		`</domain:name></domain:delete></delete>` + eppClose("d1")
}

func TestSimServerRGPAndDSOptions(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)),
		epp.WithRGP(true), epp.WithRGPPeriods(48*time.Hour, 24*time.Hour, 12*time.Hour), epp.WithMaxDSRecords(2))
	c := dialSim(t, sim.Addr(), sim)
	c.login()

	assert.Contains(t, c.mustSend(dsUpdate("a.example", "1", "2", "3")), `code="2306"`)
	assert.Contains(t, c.mustSend(dsUpdate("a.example", "1", "2")), `code="1000"`)

	assert.Contains(t, c.mustSend(domainDelete("a.example")), `code="1001"`)
	info := c.domainInfo("a.example")
	assert.Contains(t, info, "redemptionPeriod")

	// 48h redemption + 24h pendingDelete = 72h, then the domain is purged.
	_, err := sim.Advance(72 * time.Hour)
	require.NoError(t, err)
	assert.Contains(t, c.domainInfo("a.example"), `code="2303"`)
}

func TestSimServerDefaultsRGPOff(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	c.greeting()
	// greeting was consumed; reconnect to inspect it.
	c2 := dialSim(t, sim.Addr(), sim)
	b, err := epp.ReadFrame(c2.conn)
	require.NoError(t, err)
	assert.Contains(t, string(b), "urn:ietf:params:xml:ns:secDNS-1.1")
	assert.NotContains(t, string(b), "rgp-1.0")

	c.mustSend(eppOpen + `<login><clID>u</clID><pw>p</pw><options><version>1.0</version><lang>en</lang></options>` +
		`<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login>` + eppClose("l1"))
	assert.Contains(t, c.mustSend(domainDelete("a.example")), `code="1000"`)
}

const fxInfoYAML = `version: 1
fixtures:
  - name: flaky
    match: {command: "domain:info", id: "a.example"}
    responses:
      - {code: 2400}
      - {code: 2400}
`

func TestSimServerFixturesYAMLAndReset(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)), epp.WithFixturesYAML([]byte(fxInfoYAML)))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Contains(t, c.domainInfo("a.example"), `code="2400"`)
	assert.Contains(t, c.domainInfo("a.example"), `code="2400"`)
	assert.Contains(t, c.domainInfo("a.example"), `code="1000"`)

	sim.Reset()
	c2 := dialSim(t, sim.Addr(), sim)
	c2.login()
	assert.Contains(t, c2.domainInfo("a.example"), `code="2400"`)
}

func TestSimServerFixturesFileRelativeBody(t *testing.T) {
	dir := t.TempDir()
	body := `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>from file</msg></result>` +
		`<trID><clTRID>{{clTRID}}</clTRID><svTRID>X</svTRID></trID></response></epp>`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "body.xml"), []byte(body), 0o600))
	path := filepath.Join(dir, "fx.yaml")
	require.NoError(t, os.WriteFile(path, []byte("version: 1\nfixtures:\n  - name: f\n    match: {command: \"domain:info\"}\n    respond: {file: body.xml}\n"), 0o600))
	sim := epp.NewSimServer(t, epp.WithSeedYAML([]byte(simSeed)), epp.WithFixturesFile(path))
	c := dialSim(t, sim.Addr(), sim)
	c.login()
	assert.Contains(t, c.domainInfo("a.example"), "<msg>from file</msg>")
}

func TestSimServerFixturesInvalidFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yaml")
	cases := map[string]struct {
		opt  epp.SimOption
		want []string
	}{
		"all problems": {
			epp.WithFixturesYAML([]byte("version: 1\nfixtures:\n  - {name: d, match: {command: \"domain:info\"}, respond: {code: 2400}}\n  - {name: d, match: {command: \"domain:info\"}, respond: {code: 1999}}\n")),
			[]string{"duplicate fixture name", "unknown result code 1999"},
		},
		"unknown key": {
			epp.WithFixturesYAML([]byte("version: 1\nfixtures:\n  - name: x\n    match: {cmd: x}\n    respond: {code: 2400}\n")),
			[]string{"field cmd not found"},
		},
		"file in yaml": {
			epp.WithFixturesYAML([]byte("version: 1\nfixtures:\n  - name: x\n    match: {command: \"domain:info\"}\n    respond: {file: b.xml}\n")),
			[]string{"file: needs a fixture file path"},
		},
		"missing file": {epp.WithFixturesFile(missing), []string{"read fixtures"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ft := &failT{}
			done := make(chan struct{})
			go func() {
				defer close(done)
				epp.NewSimServer(ft, tc.opt)
			}()
			<-done
			for _, w := range tc.want {
				assert.Contains(t, ft.msg, w)
			}
			for _, fn := range ft.cleanups {
				fn()
			}
		})
	}
}

func (c *simClient) loginAs(id string, svcs string) string {
	c.t.Helper()
	c.greeting()
	return c.mustSend(eppOpen + `<login><clID>` + id + `</clID><pw>p</pw><options><version>1.0</version><lang>en</lang></options>` +
		`<svcs>` + svcs + `</svcs></login>` + eppClose("l1"))
}

const domainSvc = `<objURI>urn:ietf:params:xml:ns:domain-1.0</objURI>`

func (c *simClient) transferRequest(name, pw string) string {
	c.t.Helper()
	return c.mustSend(eppOpen + `<transfer op="request"><domain:transfer xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">` +
		`<domain:name>` + name + `</domain:name><domain:authInfo><domain:pw>` + pw + `</domain:pw></domain:authInfo>` +
		`</domain:transfer></transfer>` + eppClose("t1"))
}

func TestSimServerWithProfileGreeting(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithProfile("nicat"))
	c := dialSim(t, sim.Addr(), sim)
	b, err := epp.ReadFrame(c.conn)
	require.NoError(t, err)
	assert.Contains(t, string(b), "<svID>epp-mock nicat: documentation-based, not OT&amp;E-verified</svID>")
}

func TestSimServerWithProfileUnknown(t *testing.T) {
	ft := &failT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		epp.NewSimServer(ft, epp.WithProfile("bogus"))
	}()
	<-done
	assert.Contains(t, ft.msg, `unknown profile "bogus" (want generic, nicat, internetx or eurid)`)
	for _, fn := range ft.cleanups {
		fn()
	}
}

func TestSimServerNicatImmediateTransfer(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithProfile("nicat"), epp.WithSeedYAML([]byte(simSeed)))
	c := dialSim(t, sim.Addr(), sim)
	require.Contains(t, c.loginAs("b", domainSvc), `code="1000"`)
	assert.Contains(t, c.transferRequest("a.example", "s3cretAuth"), `code="1000"`)
}

func TestSimServerTransferWindowOverridesProfile(t *testing.T) {
	for name, opts := range map[string][]epp.SimOption{
		"profile-first": {epp.WithProfile("nicat"), epp.WithTransferWindow(time.Hour)},
		"window-first":  {epp.WithTransferWindow(time.Hour), epp.WithProfile("nicat")},
	} {
		t.Run(name, func(t *testing.T) {
			sim := epp.NewSimServer(t, append(opts, epp.WithSeedYAML([]byte(simSeed)))...)
			c := dialSim(t, sim.Addr(), sim)
			require.Contains(t, c.loginAs("b", domainSvc), `code="1000"`)
			assert.Contains(t, c.transferRequest("a.example", "s3cretAuth"), `code="1001"`)
		})
	}
}

func TestSimServerStrictServices(t *testing.T) {
	sim := epp.NewSimServer(t, epp.WithStrictServices())
	c := dialSim(t, sim.Addr(), sim)
	r := c.loginAs("u", domainSvc+`<svcExtension><extURI>urn:example:not-offered-1.0</extURI></svcExtension>`)
	assert.Contains(t, r, `code="2307"`)
}

func TestNewSimServerReplayStrictNoReplay(t *testing.T) {
	ft := &failT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		epp.NewSimServer(ft, epp.WithReplayStrict())
	}()
	<-done
	assert.Contains(t, ft.msg, "replay")
}

func TestPublicDefaultTransferWindow(t *testing.T) {
	assert.Equal(t, 15*time.Second, epp.DefaultTransferWindow)
}
