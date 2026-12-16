//go:build smoke

package smoke

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	eppNS  = "urn:ietf:params:xml:ns:epp-1.0"
	domNS  = "urn:ietf:params:xml:ns:domain-1.0"
	conNS  = "urn:ietf:params:xml:ns:contact-1.0"
	hostNS = "urn:ietf:params:xml:ns:host-1.0"
)

func readFrame(t *testing.T, r io.Reader) string {
	t.Helper()
	var hdr [4]byte
	_, err := io.ReadFull(r, hdr[:])
	require.NoError(t, err, "read frame header")
	n := binary.BigEndian.Uint32(hdr[:])
	require.Greater(t, n, uint32(4), "frame length")
	body := make([]byte, n-4)
	_, err = io.ReadFull(r, body)
	require.NoError(t, err, "read frame body")
	return string(body)
}

// writeFrame writes an EPP frame; the 4-byte length includes the header (RFC 5734).
func writeFrame(t *testing.T, w io.Writer, body string) {
	t.Helper()
	buf := make([]byte, 4, 4+len(body))
	binary.BigEndian.PutUint32(buf, uint32(4+len(body))) //nolint:gosec // smoke payloads are tiny
	buf = append(buf, body...)
	_, err := w.Write(buf)
	require.NoError(t, err, "write frame")
}

func roundTrip(t *testing.T, c net.Conn, body string) string {
	t.Helper()
	writeFrame(t, c, body)
	return readFrame(t, c)
}

func cmd(inner, clTRID string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="` + eppNS + `"><command>` + inner +
		`<clTRID>` + clTRID + `</clTRID></command></epp>`
}

func objCmd(obj, op, ns, body, clTRID string) string {
	return cmd("<"+op+"><"+obj+":"+op+" xmlns:"+obj+`="`+ns+`">`+body+"</"+obj+":"+op+"></"+op+">", clTRID)
}

// TestSmokeSequence runs login, contact create, domain create/info/delete/info and logout against EPP_SMOKE_ADDR.
func TestSmokeSequence(t *testing.T) {
	addr := os.Getenv("EPP_SMOKE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:7700"
	}
	mode := os.Getenv("EPP_SMOKE_MODE")
	if mode != "stateful" && mode != "stateless" {
		t.Fatalf("EPP_SMOKE_MODE must be stateful or stateless, got %q", mode)
	}
	stateful := mode == "stateful"

	c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed mock certificate
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))

	require.Contains(t, readFrame(t, c), "<greeting")

	login := cmd(`<login><clID>smoke-registrar</clID><pw>smoke-password</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>`+
		domNS+`</objURI><objURI>`+conNS+`</objURI><objURI>`+hostNS+`</objURI></svcs></login>`, "SMK-1")
	require.Contains(t, roundTrip(t, c, login), `code="1000"`)

	contact := `<contact:id>smoke-c1</contact:id><contact:postalInfo type="int"><contact:name>Jane Doe</contact:name><contact:org>Example Org</contact:org><contact:addr><contact:street>1 Main St</contact:street><contact:city>Berlin</contact:city><contact:pc>10115</contact:pc><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo><contact:voice x="12">+49.301234567</contact:voice><contact:email>jane@example.com</contact:email><contact:authInfo><contact:pw>s3cret-pw</contact:pw></contact:authInfo>`
	require.Contains(t, roundTrip(t, c, objCmd("contact", "create", conNS, contact, "SMK-2")), `code="1000"`)

	create := `<domain:name>smoke-example.com</domain:name><domain:registrant>smoke-c1</domain:registrant><domain:authInfo><domain:pw>Sm0ke-Auth!</domain:pw></domain:authInfo>`
	require.Contains(t, roundTrip(t, c, objCmd("domain", "create", domNS, create, "SMK-3")), `code="1000"`)

	info := objCmd("domain", "info", domNS, `<domain:name>smoke-example.com</domain:name>`, "SMK-4")
	got := roundTrip(t, c, info)
	require.Contains(t, got, `code="1000"`)
	if stateful {
		require.Contains(t, got, `<domain:name>smoke-example.com</domain:name>`)
	} else {
		require.NotContains(t, got, `<resData>`)
	}

	del := objCmd("domain", "delete", domNS, `<domain:name>smoke-example.com</domain:name>`, "SMK-5")
	require.Contains(t, roundTrip(t, c, del), `code="1000"`)

	got = roundTrip(t, c, strings.Replace(info, "SMK-4", "SMK-6", 1))
	if stateful {
		require.Contains(t, got, `code="2303"`)
	} else {
		require.Contains(t, got, `code="1000"`)
	}

	require.Contains(t, roundTrip(t, c, cmd(`<logout/>`, "SMK-7")), `code="1500"`)
}

// dialRegistrar opens a TLS session, reads the greeting and logs in as clID.
func dialRegistrar(t *testing.T, addr, clID string) net.Conn {
	t.Helper()
	c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed mock certificate
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(30*time.Second)))
	require.Contains(t, readFrame(t, c), "<greeting")
	login := cmd(`<login><clID>`+clID+`</clID><pw>smoke-password</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>`+
		domNS+`</objURI><objURI>`+conNS+`</objURI><objURI>`+hostNS+`</objURI></svcs></login>`, clID+"-login")
	require.Contains(t, roundTrip(t, c, login), `code="1000"`)
	return c
}

// adminPost posts a JSON body to the admin API with a Bearer token and returns the decoded 200 response.
func adminPost(t *testing.T, addr, token, path, body string) map[string]any {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode, "admin %s", path)
	var out map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}

var msgIDRe = regexp.MustCompile(`<msgQ[^>]*\bid="([^"]+)"`)

// TestSmokeTransferPollClock runs a two-registrar transfer, advances the simulator clock through the admin
// API and drains poll req/ack on both sides. Env-only configuration (EPP_SMOKE_*).
func TestSmokeTransferPollClock(t *testing.T) {
	if os.Getenv("EPP_SMOKE_MODE") != "stateful" {
		t.Skipf("transfer/poll/clock steps need stateful mode (EPP_SMOKE_MODE=%q)", os.Getenv("EPP_SMOKE_MODE"))
	}
	adminAddr := os.Getenv("EPP_SMOKE_ADMIN_ADDR")
	if adminAddr == "" {
		t.Skip("EPP_SMOKE_ADMIN_ADDR is not set")
	}
	token := os.Getenv("EPP_SMOKE_ADMIN_TOKEN")
	if token == "" {
		t.Skip("EPP_SMOKE_ADMIN_TOKEN is not set")
	}
	addr := os.Getenv("EPP_SMOKE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:7700"
	}

	a := dialRegistrar(t, addr, "smoke-a")
	b := dialRegistrar(t, addr, "smoke-b")

	name := fmt.Sprintf("smoke-xfer-%d.com", time.Now().UnixNano())
	contact := `<contact:id>xfer-c1</contact:id><contact:postalInfo type="int"><contact:name>Jane Doe</contact:name><contact:org>Example Org</contact:org><contact:addr><contact:street>1 Main St</contact:street><contact:city>Berlin</contact:city><contact:pc>10115</contact:pc><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo><contact:voice x="12">+49.301234567</contact:voice><contact:email>jane@example.com</contact:email><contact:authInfo><contact:pw>s3cret-pw</contact:pw></contact:authInfo>`
	got := roundTrip(t, a, objCmd("contact", "create", conNS, contact, "XFR-1"))
	// A rerun against a live container finds the contact already present (2302); both are fine.
	require.True(t, strings.Contains(got, `code="1000"`) || strings.Contains(got, `code="2302"`), got)
	create := `<domain:name>` + name + `</domain:name><domain:registrant>xfer-c1</domain:registrant><domain:authInfo><domain:pw>Xfer-Auth!</domain:pw></domain:authInfo>`
	require.Contains(t, roundTrip(t, a, objCmd("domain", "create", domNS, create, "XFR-2")), `code="1000"`)

	set := adminPost(t, adminAddr, token, "/clock/set", `{"time":"2030-01-01T00:00:00Z"}`)
	require.Equal(t, "2030-01-01T00:00:00Z", set["now"])

	xfer := `<transfer op="request"><domain:transfer xmlns:domain="` + domNS + `"><domain:name>` + name +
		`</domain:name><domain:authInfo><domain:pw>Xfer-Auth!</domain:pw></domain:authInfo></domain:transfer></transfer>`
	got = roundTrip(t, b, cmd(xfer, "XFR-3"))
	require.Contains(t, got, `code="1001"`)
	require.Contains(t, got, "pending")

	// The server default transfer window is 15s; 60s is comfortably larger (note: "m" means months in the admin duration grammar).
	adv := adminPost(t, adminAddr, token, "/clock/advance", `{"duration":"60s"}`)
	require.Equal(t, "2030-01-01T00:01:00Z", adv["now"])

	// Auto-approval is lazy: it materialises when each side polls. Side A first receives the "Transfer
	// requested" notice, so drain with ack until the serverApproved message appears on each side.
	for i, side := range []struct {
		name string
		c    net.Conn
	}{{"smoke-a", a}, {"smoke-b", b}} {
		approved := false
		for n := 0; n < 5 && !approved; n++ {
			got = roundTrip(t, side.c, cmd(`<poll op="req"/>`, fmt.Sprintf("XFR-P%d-%d", i, n)))
			require.Contains(t, got, `code="1301"`, side.name)
			m := msgIDRe.FindStringSubmatch(got)
			require.Len(t, m, 2, "%s: msgQ id in %s", side.name, got)
			approved = strings.Contains(got, "serverApproved")
			ack := roundTrip(t, side.c, cmd(`<poll op="ack" msgID="`+m[1]+`"/>`, fmt.Sprintf("XFR-A%d-%d", i, n)))
			require.Contains(t, ack, `code="1000"`, side.name)
		}
		require.True(t, approved, "%s never received a serverApproved poll message", side.name)
	}
}
