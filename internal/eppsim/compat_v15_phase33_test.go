//go:build unit

package eppsim

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The rows below prove that with the Phase 33 options unset (hostAttr, restore mode) and without the new
// extension elements, output is what it was before: hostAttr answers 2102, contact create and update behave as
// before, delete is immediate, the withdraw frame answers 2001, transfers carry no payload text, restore on
// request is two-step and the greetings are unchanged. The goldens were generated from the behaviour before
// Phase 33.

const (
	p33ATEppNS = "http://www.nic.at/xsd/at-ext-epp-1.0"
	p33ATDomNS = "http://www.nic.at/xsd/at-ext-domain-1.0"
)

func p33Cfg(t *testing.T, profile string) Config {
	t.Helper()
	return phase32Cfg(t, profile)
}

// TestV15CompatHostAttrOff pins hostAttr create and update with the option unset for all four profiles.
func TestV15CompatHostAttrOff(t *testing.T) {
	var r v14Rec
	for _, profile := range v14Profiles {
		s := New(p33Cfg(t, profile))
		addr := startServer(t, s)
		a := connAs(t, addr, "reg-a")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		create := r.rt(t, a, "reg-a", objCmd("domain", "create", `<domain:name>h.example</domain:name><domain:ns><domain:hostAttr><domain:hostName>ns9.ext.net</domain:hostName></domain:hostAttr></domain:ns><domain:registrant>regc1</domain:registrant>`, "HA-1"))
		upd := r.rt(t, a, "reg-a", domUpdate("example.com", `<domain:add><domain:ns><domain:hostAttr><domain:hostName>ns1.ext.net</domain:hostName></domain:hostAttr></domain:ns></domain:add>`, "HA-2"))
		for _, got := range []string{create, upd} {
			assert.Contains(t, got, `code="2102"`, profile)
		}
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "HA-3"))
	}
	v14Check(t, "v1.5.0-phase33-hostattr-off.golden", r.b.String())
}

// TestV15CompatContactCreateUpdate pins contact create, info and update with a normal id and password for all
// profiles, and the generic profile's handling of an empty password (the id auto is asserted, not recorded).
func TestV15CompatContactCreateUpdate(t *testing.T) {
	var r v14Rec
	for _, profile := range v14Profiles {
		s := New(p33Cfg(t, profile))
		addr := startServer(t, s)
		a := connAs(t, addr, "reg-a")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		r.rt(t, a, "reg-a", validContact("norm-1", "CC-1"))
		r.rt(t, a, "reg-a", contactInfo("norm-1", "", "CC-2"))
		r.rt(t, a, "reg-a", contactUpdate("norm-1", `<contact:chg><contact:email>new@example.com</contact:email></contact:chg>`, "CC-3"))
		r.rt(t, a, "reg-a", contactInfo("norm-1", "", "CC-4"))
	}
	s := New(p33Cfg(t, "generic"))
	addr := startServer(t, s)
	a := connAs(t, addr, "reg-a")
	// The id auto is asserted but not recorded: fixture scans reject it as a contact id.
	assert.Contains(t, roundTrip(t, a, objCmd("contact", "create", validContactBody("auto"), "CC-5")), `code="1000"`)
	assert.Contains(t, roundTrip(t, a, contactInfo("auto", "", "CC-6")), `<contact:id>auto</contact:id>`)
	r.b.WriteString("-- generic empty password\n")
	body := validContactBody("empty-1")
	body = body[:strings.Index(body, "<contact:authInfo>")] + `<contact:authInfo><contact:pw/></contact:authInfo>`
	got := r.rt(t, a, "reg-a", objCmd("contact", "create", body, "CC-7"))
	assert.Contains(t, got, `code="2003"`)
	v14Check(t, "v1.5.0-phase33-contact.golden", r.b.String())
}

// TestV15CompatDeleteAndClockAdvance pins an immediate delete, a clock advance with nothing scheduled and the
// poll queue afterwards, for all profiles.
func TestV15CompatDeleteAndClockAdvance(t *testing.T) {
	var r v14Rec
	for _, profile := range v14Profiles {
		s := New(p33Cfg(t, profile))
		addr := startServer(t, s)
		a := connAs(t, addr, "reg-a")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		r.rt(t, a, "reg-a", domDelete("other.com", "DC-1"))
		r.rt(t, a, "reg-a", domInfo("other.com", "", "", "DC-2"))
		_, err := s.Advance(31 * 24 * time.Hour)
		require.NoError(t, err)
		r.b.WriteString("-- advance 31d\n")
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "DC-3"))
		r.rt(t, a, "reg-a", pollFrame("req", "", "DC-4"))
	}
	v14Check(t, "v1.5.0-phase33-delete-advance.golden", r.b.String())
}

// TestV15CompatWithdrawFrameUnchanged pins the withdraw frame under the profiles that do not handle it.
func TestV15CompatWithdrawFrameUnchanged(t *testing.T) {
	frame := xmlDecl + `<epp xmlns="` + eppNS + `"><extension><command xmlns="` + p33ATEppNS + `"><withdraw>` +
		`<domain:withdraw xmlns:domain="` + p33ATDomNS + `"><domain:name>example.com</domain:name><domain:zd value="1"/>` +
		`</domain:withdraw></withdraw><clTRID>WD-1</clTRID></command></extension></epp>`
	var r v14Rec
	for _, profile := range []string{"generic", "eurid", "internetx"} {
		s := New(p33Cfg(t, profile))
		addr := startServer(t, s)
		a := connAs(t, addr, "reg-a")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		got := r.rt(t, a, "reg-a", frame)
		assert.Contains(t, got, `code="2001"`, profile)
		assert.Contains(t, got, "no command element", profile)
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "WD-2"))
	}
	v14Check(t, "v1.5.0-phase33-withdraw-frame.golden", r.b.String())
}

// TestV15CompatTransferNoExtension pins a transfer request and a reject without any extension element, and the
// poll texts of both sides, for all profiles. The reject text has no nackReason suffix.
func TestV15CompatTransferNoExtension(t *testing.T) {
	var r v14Rec
	for _, profile := range v14Profiles {
		cfg := p33Cfg(t, profile)
		cfg.TransferWindow = time.Hour
		s := New(cfg)
		addr := startServer(t, s)
		a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
		fmt.Fprintf(&r.b, "-- profile %s\n", profile)
		r.rt(t, b, "reg-b", domTransfer("example.com", "request", "pw-ex", "", "", "TR-1"))
		r.rt(t, a, "reg-a", domTransfer("example.com", "reject", "", "", "", "TR-2"))
		r.rt(t, b, "reg-b", domTransfer("example.com", "query", "", "", "", "TR-3"))
		for i := 1; i <= 4; i++ {
			pa := r.rt(t, a, "reg-a", pollFrame("req", "", fmt.Sprintf("TR-A%d", i)))
			pb := r.rt(t, b, "reg-b", pollFrame("req", "", fmt.Sprintf("TR-B%d", i)))
			assert.NotContains(t, pa+pb, "nackReason", profile)
			r.rt(t, a, "reg-a", pollFrame("ack", fmt.Sprintf("%d", i), fmt.Sprintf("TR-AA%d", i)))
			r.rt(t, b, "reg-b", pollFrame("ack", fmt.Sprintf("%d", i), fmt.Sprintf("TR-BA%d", i)))
		}
	}
	v14Check(t, "v1.5.0-phase33-transfer.golden", r.b.String())
}

// TestV15CompatRestoreRequestDefaultMode pins the two-step restore (request enters pendingRestore, report
// completes) with the restore mode unset, and the greeting of every profile.
func TestV15CompatRestoreRequestDefaultMode(t *testing.T) {
	var r v14Rec
	for _, profile := range v14Profiles {
		cfg := p33Cfg(t, profile)
		cfg.RGP = true
		s := New(cfg)
		addr := startServer(t, s)
		fmt.Fprintf(&r.b, "-- profile %s greeting\n%s\n", profile, dialServerRaw(t, addr))
		a := connAs(t, addr, "reg-a")
		r.rt(t, a, "reg-a", domDelete("example.com", "RS-1"))
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "RS-2"))
		got := r.rt(t, a, "reg-a", reqRestore("example.com", "RS-3"))
		assert.Contains(t, got, "pendingRestore", profile)
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "RS-4"))
		r.rt(t, a, "reg-a", repRestore("example.com", fullReport(), "RS-5"))
		r.rt(t, a, "reg-a", domInfo("example.com", "", "", "RS-6"))
	}
	v14Check(t, "v1.5.0-phase33-restore-greeting.golden", r.b.String())
}
