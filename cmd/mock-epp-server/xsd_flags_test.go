//go:build unit

package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/pkg/epp/frame"
)

func TestValidateResponsesFlagEnv(t *testing.T) {
	var cfg eppsim.Config
	o, err := parseLife(t)
	require.NoError(t, err)
	o.xsd.apply(&cfg)
	assert.False(t, cfg.ValidateResponses)
	assert.False(t, cfg.ValidateReplayed)

	o, err = parseLife(t, "--validate-responses", "--validate-responses-include-replay")
	require.NoError(t, err)
	require.NoError(t, o.xsd.validate())
	o.xsd.apply(&cfg)
	assert.True(t, cfg.ValidateResponses)
	assert.True(t, cfg.ValidateReplayed)

	t.Setenv(envValidateResponses, "1")
	o, err = parseLife(t)
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.xsd.apply(&cfg)
	assert.True(t, cfg.ValidateResponses)

	o, err = parseLife(t, "--validate-responses=false")
	require.NoError(t, err)
	cfg = eppsim.Config{}
	o.xsd.apply(&cfg)
	assert.False(t, cfg.ValidateResponses, "flag wins over env")
}

func TestValidateResponsesMisuseExitsTwo(t *testing.T) {
	assert.Equal(t, 2, run([]string{"-validate-responses-include-replay", "-addr", "127.0.0.1:0"}))
	t.Setenv(envValidateResponses, "banana")
	assert.Equal(t, 2, run([]string{"-addr", "127.0.0.1:0"}))
}

func TestValidateResponsesEndToEndMetrics(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	admin := ln.Addr().String()
	require.NoError(t, ln.Close())
	lines := startUntil(t, "max frame payload", "--mode=stateful", "--addr=127.0.0.1:0", "--admin-addr="+admin, "--validate-responses")
	assert.Contains(t, fmt.Sprint(lines), "validate-responses=true (flag)")
	var body string
	require.Eventually(t, func() bool {
		resp, err := http.Get("http://" + admin + "/metrics")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body = string(b)
		return resp.StatusCode == 200
	}, 5*time.Second, 50*time.Millisecond)
	assert.Contains(t, body, `epp_mock_xsd_failures_total{direction="response",outcome="logged"} 0`)
}

func TestValidateRequestsFlagEnv(t *testing.T) {
	var cfg eppsim.Config
	o, err := parseLife(t)
	require.NoError(t, err)
	require.NoError(t, o.xsd.validate())
	o.xsd.apply(&cfg)
	assert.Equal(t, eppsim.ValidateOff, cfg.ValidateRequests)

	o, err = parseLife(t, "--validate-requests=warn")
	require.NoError(t, err)
	o.xsd.apply(&cfg)
	assert.Equal(t, eppsim.ValidateWarn, cfg.ValidateRequests)

	t.Setenv(envValidateRequests, "reject")
	o, err = parseLife(t)
	require.NoError(t, err)
	o.xsd.apply(&cfg)
	assert.Equal(t, eppsim.ValidateReject, cfg.ValidateRequests, "env sets the default")

	o, err = parseLife(t, "--validate-requests=off")
	require.NoError(t, err)
	o.xsd.apply(&cfg)
	assert.Equal(t, eppsim.ValidateOff, cfg.ValidateRequests, "flag wins over env")
}

func TestValidateRequestsBadModeExitsTwo(t *testing.T) {
	assert.Equal(t, 2, run([]string{"-validate-requests", "bogus", "-addr", "127.0.0.1:0"}))
	t.Setenv(envValidateRequests, "bogus")
	assert.Equal(t, 2, run([]string{"-addr", "127.0.0.1:0"}))
	o, err := parseLife(t)
	require.NoError(t, err)
	assert.ErrorContains(t, o.xsd.validate(), `unknown mode "bogus" (want off, warn or reject)`)
}

func TestValidateRequestsRejectEndToEnd(t *testing.T) {
	free := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer ln.Close()
		return ln.Addr().String()
	}
	addr, admin := free(), free()
	lines := startUntil(t, "max frame payload", "--mode=stateful", "--addr="+addr, "--admin-addr="+admin, "--validate-requests=reject")
	assert.Contains(t, fmt.Sprint(lines), "validate-requests=reject (flag)")

	var conn *tls.Conn
	require.Eventually(t, func() bool {
		c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test against own mock
		if err != nil {
			return false
		}
		conn = c
		return true
	}, 5*time.Second, 50*time.Millisecond)
	defer conn.Close()
	_, err := frame.ReadFrame(conn)
	require.NoError(t, err, "greeting")
	bad := `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create><host:create xmlns:host="urn:ietf:params:xml:ns:host-1.0"><host:name></host:name></host:create></create><clTRID>BAD-0001</clTRID></command></epp>`
	require.NoError(t, frame.WriteFrame(conn, []byte(bad)))
	resp, err := frame.ReadFrame(conn)
	require.NoError(t, err)
	assert.Contains(t, string(resp), `code="2001"`)

	var body string
	require.Eventually(t, func() bool {
		r, err := http.Get("http://" + admin + "/metrics")
		if err != nil {
			return false
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		return r.StatusCode == 200
	}, 5*time.Second, 50*time.Millisecond)
	assert.Contains(t, body, `epp_mock_xsd_failures_total{direction="request",outcome="reject"} 1`)
}

const xsdDirExNS = "urn:example:unknown-1.0"

const xsdDirExSchema = `<?xml version="1.0"?>
<schema xmlns="http://www.w3.org/2001/XMLSchema" targetNamespace="` + xsdDirExNS + `" elementFormDefault="qualified">
 <element name="thing"><simpleType><restriction base="token"><maxLength value="5"/></restriction></simpleType></element>
</schema>`

const xsdDirHostNS = "urn:ietf:params:xml:ns:host-1.0"

// strict copy of the host schema (same targetNamespace) keeping the type domain-1.0 imports.
const xsdDirHostOverride = `<?xml version="1.0"?>
<schema xmlns="http://www.w3.org/2001/XMLSchema" targetNamespace="` + xsdDirHostNS + `" elementFormDefault="qualified">
 <complexType name="addrType"><simpleContent><extension base="token"><attribute name="ip" type="token"/></extension></simpleContent></complexType>
 <element name="check"><complexType><sequence><element name="name" type="token" maxOccurs="unbounded"/></sequence></complexType></element>
</schema>`

// extRequest logs in against a started server and sends one check with an extension element holding val.
func extRequest(t *testing.T, addr, val string) string {
	t.Helper()
	var conn *tls.Conn
	require.Eventually(t, func() bool {
		c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test against own mock
		if err != nil {
			return false
		}
		conn = c
		return true
	}, 5*time.Second, 50*time.Millisecond)
	defer conn.Close()
	_, err := frame.ReadFrame(conn)
	require.NoError(t, err)
	login := `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login><clID>FAKE-ID</clID><pw>secret-pw1</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login><clTRID>L-1</clTRID></command></epp>`
	require.NoError(t, frame.WriteFrame(conn, []byte(login)))
	_, err = frame.ReadFrame(conn)
	require.NoError(t, err)
	req := `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:check></check><extension><ex:thing xmlns:ex="` + xsdDirExNS + `">` + val + `</ex:thing></extension><clTRID>X-1</clTRID></command></epp>`
	require.NoError(t, frame.WriteFrame(conn, []byte(req)))
	resp, err := frame.ReadFrame(conn)
	require.NoError(t, err)
	return string(resp)
}

func TestXSDDirEndToEnd(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ex.xsd"), []byte(xsdDirExSchema), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "host.xsd"), []byte(xsdDirHostOverride), 0o644))

	addr := freeAddr(t)
	lines := startUntil(t, "max frame payload", "--mode=stateful", "--addr="+addr, "--validate-requests=reject", "--xsd-dir="+dir)
	joined := strings.Join(lines, "\n")
	assert.Contains(t, joined, "overrides the bundled schema for namespace "+xsdDirHostNS)
	assert.Contains(t, joined, "xsd-dir="+dir+" (flag)")
	assert.NotContains(t, joined, "xsd-dir has no effect")
	assert.Contains(t, extRequest(t, addr, "toolongvalue"), `code="2001"`)
	assert.NotContains(t, extRequest(t, addr, "ok"), `code="2001"`)

	// Same bad element without --xsd-dir: namespace is skipped, request passes.
	addr2 := freeAddr(t)
	startUntil(t, "max frame payload", "--mode=stateful", "--addr="+addr2, "--validate-requests=reject")
	assert.NotContains(t, extRequest(t, addr2, "toolongvalue"), `code="2001"`)
}

func TestXSDDirNoEffectNotice(t *testing.T) {
	dir := t.TempDir()
	lines := startUntil(t, "max frame payload", "--mode=stateful", "--addr="+freeAddr(t), "--xsd-dir="+dir)
	assert.Contains(t, strings.Join(lines, "\n"), "xsd-dir has no effect without a validation option")
}

func TestXSDDirBadExitsTwo(t *testing.T) {
	assert.Equal(t, 2, run([]string{"-xsd-dir", "/nonexistent", "-addr", "127.0.0.1:0"}))
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "broken.xsd"), []byte(`<schema xmlns="http://www.w3.org/2001/XMLSchema"><element name="a" type="nope:zzz"/>`), 0o644))
	assert.Equal(t, 2, run([]string{"-xsd-dir", dir, "-addr", "127.0.0.1:0"}))
	t.Setenv(envXSDDir, "/nonexistent")
	assert.Equal(t, 2, run([]string{"-addr", "127.0.0.1:0"}))
}
