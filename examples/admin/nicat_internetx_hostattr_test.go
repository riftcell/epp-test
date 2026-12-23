//go:build unit

package admin_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the inline nameserver (hostAttr), nic.at and InterNetX profile, and
// restore-on-request doc sections. Each test runs against the in-process simulator on the virtual clock, so no
// network and no waiting is involved.

const profileSeed = baseSeed + `
  - id: rb-con1
    clID: reg-b
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Rita
        addr:
          city: Berlin
          cc: DE
    email: rita@example.com
  - id: rb-con2
    clID: reg-b
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Tom
        addr:
          city: Berlin
          cc: DE
    email: tom@example.com
hosts:
  - name: ns1.other.net
    clID: reg-b
  - name: ns2.other.net
    clID: reg-b
domains:
  - name: example.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ex
    exDate: "+30d"
  - name: other.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ot
    exDate: "+30d"
`

// inner returns the command body of a frame built with eppOpen and eppClose, so doc blocks can show it without the
// envelope.
func inner(frame string) string {
	body := strings.TrimPrefix(frame, eppOpen)
	return body[:strings.Index(body, "<clTRID>")]
}

// Doc snippets. Each is built from the same helpers the tests send, and the tests assert the request carries it.
var (
	hostAttrNSSample = `<domain:ns>` + hostAttrXML("ns1.attr.example", "192.0.2.1", "2001:db8::1") +
		hostAttrXML("ns2.other.net") + `</domain:ns>`
	autoContactCreateSample  = inner(contactCreateXML("auto", `<contact:pw>s3cret</contact:pw>`))
	autoContactCreDataSample = `<resData><contact:creData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0">` +
		`<contact:id>TKHXB8-NICAT</contact:id><contact:crDate>2026-01-01T00:00:00Z</contact:crDate></contact:creData></resData>`
	nicatScheduleSample = inner(nicatScheduleXML("example.com", "expiration"))
	nicatWithdrawSample = strings.TrimPrefix(
		nicatWithdrawXML(`<domain:name>example.com</domain:name><domain:zd value="1"/>`), `<?xml version="1.0" encoding="UTF-8"?>`)
	rgpRestoreRequestSample = `<extension><rgp:update xmlns:rgp="` + rgpExtNS + `"><rgp:restore op="request"></rgp:restore></rgp:update></extension>`
)

const transferPayload = `<domainrobot:ns><domain:hostObj>ns1.other.net</domain:hostObj><domain:hostObj>ns2.other.net</domain:hostObj></domainrobot:ns>` +
	`<domainrobot:registrant>rb-con1</domainrobot:registrant><domainrobot:contact type="tech">rb-con2</domainrobot:contact>` +
	`<domainrobot:nsEntry>ns9.other.net</domainrobot:nsEntry>`

var transferRequestSample = inner(domainTransferXML("request", "example.com", "pw-ex", domainrobotTransferExt(transferPayload)))

func ok(t *testing.T, got string) {
	t.Helper()
	require.Contains(t, got, `code="1000"`, got)
}

func hostAttrSim(t *testing.T, opts ...eppmock.SimOption) (*eppmock.SimServer, func(string) string) {
	t.Helper()
	opts = append([]eppmock.SimOption{eppmock.WithSeedYAML([]byte(profileSeed))}, opts...)
	sim := startSim(t, opts...)
	conn, resp := loginAs(t, sim, "reg-a", "pw")
	require.Contains(t, resp, `code="1000"`)
	return sim, func(x string) string { return send(t, conn, x) }
}

// OBJ-09: inline nameservers.
func TestHostAttr_CreateInfoUpdate(t *testing.T) {
	_, a := hostAttrSim(t, eppmock.WithHostAttr())

	glue := hostAttrXML("ns1.attr.example", "192.0.2.1", "2001:db8::1")
	ext := hostAttrXML("ns2.other.net")
	create := domainCreateNSXML("attr.example", glue+ext)
	require.Contains(t, create, hostAttrNSSample)
	ok(t, a(create))

	info := a(infoDomainXML("attr.example"))
	ok(t, info)
	assert.Contains(t, info, hostAttrNSSample)
	assert.Contains(t, info, `<domain:hostAttr><domain:hostName>ns1.attr.example</domain:hostName>`+
		`<domain:hostAddr ip="v4">192.0.2.1</domain:hostAddr><domain:hostAddr ip="v6">2001:db8::1</domain:hostAddr></domain:hostAttr>`)
	assert.Contains(t, info, `<domain:hostAttr><domain:hostName>ns2.other.net</domain:hostName></domain:hostAttr>`)

	t.Run("add and remove by name", func(t *testing.T) {
		ok(t, a(domainUpdateXML("attr.example", `<domain:add><domain:ns>`+hostAttrXML("ns3.other.net")+`</domain:ns></domain:add>`)))
		ok(t, a(domainUpdateXML("attr.example", `<domain:rem><domain:ns>`+hostAttrXML("ns3.other.net", "192.0.2.9")+`</domain:ns></domain:rem>`)))
	})
	t.Run("rem of an absent name 2303", func(t *testing.T) {
		got := a(domainUpdateXML("attr.example", `<domain:rem><domain:ns>`+hostAttrXML("ns3.other.net")+`</domain:ns></domain:rem>`))
		assert.Contains(t, got, `code="2303"`)
	})
	t.Run("mixed forms 2306", func(t *testing.T) {
		mixed := `<domain:hostObj>ns1.other.net</domain:hostObj>` + hostAttrXML("ns2.other.net")
		assert.Contains(t, a(domainCreateNSXML("mixed.example", mixed)), `code="2306"`)
		got := a(domainUpdateXML("attr.example", `<domain:add><domain:ns><domain:hostObj>ns1.other.net</domain:hostObj></domain:ns></domain:add>`))
		assert.Contains(t, got, `code="2306"`)
	})
	t.Run("glue without address 2306", func(t *testing.T) {
		got := a(domainCreateNSXML("glue.example", hostAttrXML("ns1.glue.example")+hostAttrXML("ns2.other.net")))
		assert.Contains(t, got, `code="2306"`)
	})
}

func TestHostAttr_OffAnswers2102(t *testing.T) {
	_, a := hostAttrSim(t)
	got := a(domainCreateNSXML("attr.example", hostAttrXML("ns1.other.net")+hostAttrXML("ns2.other.net")))
	assert.Contains(t, got, `code="2102"`)
	assert.Contains(t, got, "hostAttr is not supported; create the host and use hostObj")
}

func TestHostAttr_LifecycleDefaults(t *testing.T) {
	create := domainCreateNSXML("attr.example", hostAttrXML("ns1.other.net")+hostAttrXML("ns2.other.net"))
	for profile, want := range map[string]string{"nicat": `code="1000"`, "internetx": `code="1000"`, "eurid": `code="2102"`} {
		_, a := hostAttrSim(t, eppmock.WithProfile(profile), eppmock.WithLifecycleDefaults())
		assert.Contains(t, a(create), want, profile)
	}
}

var nicatHandle = regexp.MustCompile(`<contact:id>([A-Z0-9]{6}-NICAT)</contact:id>`)

// PROF-19: the nic.at auto handle.
func TestNicat_AutoContactHandle(t *testing.T) {
	var handles [2]string
	for i := range handles {
		_, a := hostAttrSim(t, eppmock.WithProfile("nicat"), eppmock.WithRandSeed(7))
		req := contactCreateXML("auto", `<contact:pw>s3cret</contact:pw>`)
		require.Contains(t, req, autoContactCreateSample)
		got := a(req)
		ok(t, got)
		assert.Contains(t, got, autoContactCreDataSample, "seed 7 draws TKHXB8")
		m := nicatHandle.FindStringSubmatch(got)
		require.NotNil(t, m, got)
		handles[i] = m[1]
		assert.Contains(t, a(contactInfoXML(m[1])), `code="1000"`)
	}
	assert.Equal(t, handles[0], handles[1], "the same seed gives the same handle")

	t.Run("generic keeps auto literal", func(t *testing.T) {
		_, a := hostAttrSim(t)
		ok(t, a(contactCreateXML("auto", `<contact:pw>s3cret</contact:pw>`)))
		assert.Contains(t, a(contactInfoXML("auto")), `<contact:id>auto</contact:id>`)
	})
}

// PROF-20: an empty contact password.
func TestNicat_EmptyContactAuthInfo(t *testing.T) {
	sim := startSim(t, eppmock.WithSeedYAML([]byte(profileSeed)), eppmock.WithProfile("nicat"), eppmock.WithContactTransfer())
	conn, resp := loginAs(t, sim, "reg-a", "pw")
	require.Contains(t, resp, `code="1000"`)
	ok(t, send(t, conn, contactCreateXML("empty-1", `<contact:pw/>`)))
	info := send(t, conn, contactInfoXML("empty-1"))
	ok(t, info)
	assert.NotContains(t, info, "contact:authInfo")

	other, resp := loginAs(t, sim, "reg-b", "pw")
	require.Contains(t, resp, `code="1000"`)
	assert.Contains(t, send(t, other, contactTransferXML("empty-1", "x")), `code="2202"`)

	t.Run("generic still refuses", func(t *testing.T) {
		_, a := hostAttrSim(t)
		assert.Contains(t, a(contactCreateXML("empty-1", `<contact:pw/>`)), `code="2003"`)
	})
}

// PROF-21: scheduled delete at the expiration date.
func TestNicat_ScheduledDeleteExpiration(t *testing.T) {
	sim, a := hostAttrSim(t, eppmock.WithProfile("nicat"))
	require.Contains(t, nicatScheduleXML("example.com", "expiration"), nicatScheduleSample)
	ok(t, a(nicatScheduleXML("example.com", "expiration")))
	info := a(infoDomainXML("example.com"))
	assert.Contains(t, info, `s="pendingDelete"`)

	t.Run("second schedule 2304", func(t *testing.T) {
		assert.Contains(t, a(nicatScheduleXML("example.com", "expiration")), `code="2304"`)
	})
	t.Run("renew and transfer refused 2304", func(t *testing.T) {
		assert.Contains(t, a(renewXML("example.com", exDateFrom(t, info))), `code="2304"`)
	})
	t.Run("bad scheduledate 2005", func(t *testing.T) {
		assert.Contains(t, a(nicatScheduleXML("other.com", "tomorrow")), `code="2005"`)
		assert.Contains(t, a(infoDomainXML("other.com")), `code="1000"`)
	})
	t.Run("now stays immediate", func(t *testing.T) {
		ok(t, a(nicatScheduleXML("other.com", "now")))
		assert.Contains(t, a(infoDomainXML("other.com")), `code="2303"`)
	})

	_, err := sim.Advance(31 * 24 * time.Hour)
	require.NoError(t, err)
	assert.Contains(t, a(infoDomainXML("example.com")), `code="2303"`, "deleted at exDate")
}

// PROF-22: the nic.at withdraw command.
func TestNicat_Withdraw(t *testing.T) {
	sim := startSim(t, eppmock.WithSeedYAML([]byte(profileSeed)), eppmock.WithProfile("nicat"))
	a, resp := loginAs(t, sim, "reg-a", "pw")
	require.Contains(t, resp, `code="1000"`)
	b, resp := loginAs(t, sim, "reg-b", "pw")
	require.Contains(t, resp, `code="1000"`)

	t.Run("non-sponsor 2201", func(t *testing.T) {
		got := send(t, b, nicatWithdrawXML(`<domain:name>example.com</domain:name><domain:zd value="0"/>`))
		assert.Contains(t, got, `code="2201"`)
	})
	t.Run("bad zd 2005", func(t *testing.T) {
		got := send(t, a, nicatWithdrawXML(`<domain:name>example.com</domain:name><domain:zd value="2"/>`))
		assert.Contains(t, got, `code="2005"`)
	})

	withdraw := nicatWithdrawXML(`<domain:name>example.com</domain:name><domain:zd value="1"/>`)
	require.Contains(t, withdraw, nicatWithdrawSample)
	got := send(t, a, withdraw)
	ok(t, got)
	assert.Contains(t, send(t, a, infoDomainXML("example.com")), `code="2201"`, "the old sponsor no longer owns it")

	p, resp := loginAs(t, sim, "nic.at", "pw")
	require.Contains(t, resp, `code="1000"`)
	info := send(t, p, infoDomainXML("example.com"))
	ok(t, info)
	assert.Contains(t, info, `<domain:clID>nic.at</domain:clID>`)

	_, err := sim.Advance(365 * 24 * time.Hour)
	require.NoError(t, err)
	assert.Contains(t, send(t, p, infoDomainXML("example.com")), `code="1000"`, "no deletion timer")
}

func msgIDOf(t *testing.T, resp string) string {
	t.Helper()
	i := strings.Index(resp, `id="`)
	require.GreaterOrEqual(t, i, 0, resp)
	return strings.SplitN(resp[i+4:], `"`, 2)[0]
}

// PROF-23: the domainrobot domaintransfer payload and nackReason.
func TestInternetx_TransferExtensionApplied(t *testing.T) {
	sim := startSim(t, eppmock.WithSeedYAML([]byte(profileSeed)), eppmock.WithProfile("internetx"),
		eppmock.WithTransferWindow(time.Hour))
	a, resp := loginAs(t, sim, "reg-a", "pw")
	require.Contains(t, resp, `code="1000"`)
	b, resp := loginAs(t, sim, "reg-b", "pw")
	require.Contains(t, resp, `code="1000"`)

	request := domainTransferXML("request", "example.com", "pw-ex", domainrobotTransferExt(transferPayload))
	require.Contains(t, request, transferRequestSample)
	got := send(t, b, request)
	assert.Contains(t, got, `code="1001"`)
	ok(t, send(t, a, domainTransferXML("approve", "example.com", "", "")))

	info := send(t, b, infoDomainXML("example.com"))
	assert.Contains(t, info, `<domain:clID>reg-b</domain:clID>`)
	assert.Contains(t, info, `<domain:registrant>rb-con1</domain:registrant>`)
	assert.Contains(t, info, `<domain:contact type="tech">rb-con2</domain:contact>`)
	assert.Contains(t, info, `<domain:hostObj>ns1.other.net</domain:hostObj>`)

	t.Run("structure error 2001", func(t *testing.T) {
		got := send(t, b, domainTransferXML("request", "other.com", "pw-ot", domainrobotTransferExt(`<domainrobot:bogus/>`)))
		assert.Contains(t, got, `code="2001"`)
	})
	t.Run("value error 2005", func(t *testing.T) {
		got := send(t, b, domainTransferXML("request", "other.com", "pw-ot",
			domainrobotTransferExt(`<domainrobot:contact type="owner">abc</domainrobot:contact>`)))
		assert.Contains(t, got, `code="2005"`)
	})

	t.Run("reject with nackReason", func(t *testing.T) {
		require.Contains(t, send(t, b, domainTransferXML("request", "other.com", "pw-ot", "")), `code="1001"`)
		assert.Contains(t, send(t, a, domainTransferXML("reject", "other.com", "", domainrobotNackExt("7"))), `code="2005"`,
			"nackReason outside 1..6")
		ok(t, send(t, a, domainTransferXML("reject", "other.com", "", domainrobotNackExt("3"))))
		var texts string
		for range 10 {
			poll := send(t, b, pollReqXML())
			if !strings.Contains(poll, `code="1301"`) {
				break
			}
			texts += poll
			require.Contains(t, send(t, b, pollAckXML(msgIDOf(t, poll))), `code="1000"`)
		}
		assert.Contains(t, texts, "Transfer rejected. (nackReason 3)")
	})
}

// PROF-24: restore on request.
func TestRestoreOnRequest(t *testing.T) {
	_, a := hostAttrSim(t, eppmock.WithRGP(true), eppmock.WithRestoreMode("request"))
	assert.Contains(t, a(deleteDomainXML("example.com")), `code="1001"`)
	assert.Contains(t, a(infoDomainXML("example.com")), "redemptionPeriod")

	restore := rgpRestoreXML("example.com", "request", "")
	require.Contains(t, restore, rgpRestoreRequestSample)
	got := a(restore)
	ok(t, got)
	assert.NotContains(t, got, "rgp:upData")
	assert.NotContains(t, a(infoDomainXML("example.com")), "rgpStatus")
	assert.Contains(t, a(rgpRestoreXML("example.com", "report", rgpReportXML)), `code="2304"`, "report after request")

	t.Run("default mode is unchanged", func(t *testing.T) {
		_, a := hostAttrSim(t, eppmock.WithRGP(true))
		assert.Contains(t, a(deleteDomainXML("example.com")), `code="1001"`)
		got := a(rgpRestoreXML("example.com", "request", ""))
		ok(t, got)
		assert.Contains(t, got, "pendingRestore")
		ok(t, a(rgpRestoreXML("example.com", "report", rgpReportXML)))
	})
}
