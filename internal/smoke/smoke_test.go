//go:build smoke

package smoke

import (
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"os"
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
