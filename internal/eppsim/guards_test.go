//go:build unit

package eppsim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

const guardOK = `<command><info><domain:info xmlns:domain="` + domNS + `"><domain:name>a.example</domain:name></domain:info></info><clTRID>G-1</clTRID></command>`

const syntaxErr = `<result code="2001"><msg>Command syntax error</msg></result>`

func guardFrames() map[string]string {
	decl := `<?xml version="1.0"?>`
	open := `<epp xmlns="` + eppNS + `">`
	return map[string]string{
		"doctype":       decl + `<!DOCTYPE epp [<!ENTITY x "y">]>` + open + guardOK + `</epp>`,
		"pi":            decl + `<?foo bar?>` + open + guardOK + `</epp>`,
		"second_decl":   decl + open + `<?xml version="1.0"?>` + guardOK + `</epp>`,
		"deep":          decl + open + strings.Repeat("<x>", 64) + strings.Repeat("</x>", 64) + guardOK + `</epp>`,
		"doctype_trunc": decl + `<!DOCTYPE epp [<!ENTITY x "y">]>` + open + `<command><info><domain:info xmlns:domain="` + domNS,
	}
}

func TestGuardRejectsAndKeepsConnection(t *testing.T) {
	addr := startServer(t, New(Config{Mode: ModeStateless}))
	for name, req := range guardFrames() {
		t.Run(name, func(t *testing.T) {
			c := dialServer(t, addr)
			got := roundTrip(t, c, req)
			assert.Contains(t, got, syntaxErr)
			if name != "doctype_trunc" {
				assert.Contains(t, got, "<clTRID>G-1</clTRID>")
			}
			assert.Contains(t, roundTrip(t, c, domainInfo("OK-1")), `code="1000"`)
		})
	}
}

func TestDepthBoundaryAccepted(t *testing.T) {
	addr := startServer(t, New(Config{Mode: ModeStateless}))
	c := dialServer(t, addr)
	// root + 63 nested elements = depth 64
	req := `<?xml version="1.0"?><epp xmlns="` + eppNS + `">` + strings.Repeat("<x>", 63) + strings.Repeat("</x>", 63) + `</epp>`
	assert.NotContains(t, roundTrip(t, c, req), `code="2001"`)
}

func TestGuardOnLoginFrame(t *testing.T) {
	addr := startServer(t, New(Config{Profile: fault.FaultProfile{LoginMode: "always"}, Mode: ModeStateless}))
	c := dialServer(t, addr)
	bad := `<?xml version="1.0"?><!DOCTYPE epp []>` + strings.TrimPrefix(loginFrame("L-1"), xmlDecl)
	got := roundTrip(t, c, bad)
	assert.Contains(t, got, `code="2001"`)
	assert.NotContains(t, got, `code="2200"`)
	assert.Contains(t, roundTrip(t, c, loginFrame("L-2")), `code="2200"`)
}

func TestGuardBypassesFaultCounters(t *testing.T) {
	addr := startServer(t, New(Config{Profile: fault.FaultProfile{DisconnectAfter: 1, MalformedFrame: "garbage"}, Mode: ModeStateless}))
	c := dialServer(t, addr)
	bad := guardFrames()["doctype"]
	assert.Contains(t, roundTrip(t, c, bad), `code="2001"`)
	assert.Contains(t, roundTrip(t, c, bad), `code="2001"`)
	require.NoError(t, frame.WriteFrame(c, []byte(domainInfo("C-1"))))
	b, err := frame.ReadFrame(c)
	require.NoError(t, err)
	assert.NotContains(t, string(b), `code="1000"`) // garbage first-op response
	require.NoError(t, frame.WriteFrame(c, []byte(domainInfo("C-2"))))
	assert.True(t, readClosed(t, c))
}

func TestGuardOtherConnectionsUnaffected(t *testing.T) {
	addr := startServer(t, New(Config{Mode: ModeStateless}))
	a := dialServer(t, addr)
	b := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, a, guardFrames()["doctype"]), `code="2001"`)
	assert.Contains(t, roundTrip(t, b, domainInfo("B-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, a, domainInfo("A-1")), `code="1000"`)
}
