//go:build unit

package epp_test

import (
	"context"
	"crypto/tls"
	"flag"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/config"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/registrar/eurid"
	"github.com/riftcell/epp-test/pkg/registrar/internetx"
	"github.com/riftcell/epp-test/pkg/registrar/nicat"
)

// updateXMLCompat regenerates the v1.4.0 client frame corpus. It exists only to
// create the corpus once, while the tree still matches v1.4.0 byte for byte
// and nbio/xml is the XML library. The goldens are never regenerated.
var updateXMLCompat = flag.Bool("update-xml-compat", false, "regenerate the v1.4.0 client frame corpus (one-time use)")

const framesDir = "testdata/compat/v1.4.0"

var clTRIDRe = regexp.MustCompile(`<epp:clTRID>[^<]*</epp:clTRID>`)

// normaliseFrame replaces the per-session counter in the client transaction ID.
func normaliseFrame(b []byte) string {
	return clTRIDRe.ReplaceAllString(string(b), "<epp:clTRID>CLTRID-<N></epp:clTRID>")
}

// frameCase is one adapter operation whose wire frame is frozen.
type frameCase struct {
	name string
	kind string   // generic, eurid, nicat, internetx
	exts []string // negotiated extension namespaces
	resp []byte   // scripted server response to the operation
	call func(a *epp.GenericEPPAdapter) error
}

func newFrameAdapter(t *testing.T, c frameCase) (*epp.GenericEPPAdapter, *epp_mock.MockEPPServer, []byte) {
	t.Helper()
	srv := epp_mock.NewMockEPPServer(t)
	clientCert, err := epp_mock.GenerateClientCert(srv.CAKey, srv.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: srv.ClientPool, ServerName: "127.0.0.1"}
	host, portStr, err := net.SplitHostPort(srv.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "u", Password: "p", Extensions: c.exts}

	var g *epp.GenericEPPAdapter
	switch c.kind {
	case "generic":
		g, err = epp.NewGenericEPPAdapter("test", cfg, epp.WithTLSConfig(tlsCfg))
	case "eurid":
		var a *eurid.EURidAdapter
		a, err = eurid.NewEURidAdapter(cfg, epp.WithTLSConfig(tlsCfg))
		if err == nil {
			g = a.GenericEPPAdapter
		}
	case "nicat":
		var a *nicat.NiCATAdapter
		a, err = nicat.NewNiCATAdapter(cfg, epp.WithTLSConfig(tlsCfg))
		if err == nil {
			g = a.GenericEPPAdapter
		}
	case "internetx":
		var a *internetx.InternetXAdapter
		a, err = internetx.NewInternetXAdapter(cfg, epp.WithTLSConfig(tlsCfg))
		if err == nil {
			g = a.GenericEPPAdapter
		}
	default:
		t.Fatalf("unknown kind %q", c.kind)
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })
	g.SetClock(func() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC) })

	srv.InjectPoll(greetingWith(c.exts...))
	srv.Expect <- loginOKXML
	require.NoError(t, g.Login(context.Background()))
	select {
	case f := <-srv.Received:
		require.Equal(t, "login", command.Parse(f).Name)
		return g, srv, f
	case <-time.After(2 * time.Second):
		t.Fatal("no login frame")
		return nil, nil, nil
	}
}

// captureFrame runs one case against a fresh mock and returns the normalised
// frame the client sent for the operation under test.
func captureFrame(t *testing.T, c frameCase) string {
	t.Helper()
	g, srv, login := newFrameAdapter(t, c)
	if c.call == nil {
		return normaliseFrame(login)
	}
	srv.Expect <- c.resp
	_ = c.call(g) // result handling is covered elsewhere; only the sent frame matters here
	select {
	case f := <-srv.Received:
		return normaliseFrame(f)
	case <-time.After(2 * time.Second):
		t.Fatalf("no frame captured for %s", c.name)
		return ""
	}
}

func bg() context.Context { return context.Background() }

func frameCases() []frameCase {
	ds := registrar.DSData{KeyTag: 12345, Alg: 13, DigestType: 2, Digest: "49FD46E6C4B45C55D4AC"}
	ds2 := registrar.DSData{KeyTag: 54321, Alg: 8, DigestType: 1, Digest: "ABCDEF0123"}
	secExt := []string{registrar.SecDNSNS}
	rgpExt := []string{registrar.RGPNS}
	domReq := registrar.DomainCreateRequest{
		Name: "example.com", Registrant: "JDOE-1", AuthInfo: "secret123", Period: 2,
		Nameservers: []string{"ns1.example.com", "ns2.example.com"},
	}
	contactReq := registrar.ContactCreateRequest{
		ID: "JDOE-1", Name: "John Doe", Org: "Example Inc", Email: "jdoe@example.com",
		Street: []string{"123 Main St", "Suite 4"}, City: "Vienna", StateProvince: "W", PostalCode: "1010", CountryCode: "AT",
		Phone: "+43.12345678", Fax: "+43.87654321", AuthInfo: "secret123",
	}
	report := nicat.VerificationReport{
		Result: "success", VerificationDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Method: "ID-Check", Reference: "ref-1", Agent: "agent-1",
	}
	restore := registrar.RestoreReport{
		PreData: "pre", PostData: "post",
		DelTime: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ResTime: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		ResReason: "registrant error", Other: "other info",
	}.WithDefaults(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))

	return []frameCase{
		{"session-login", "generic", nil, nil, nil},
		{"session-login-extensions", "generic", append(append([]string{}, secExt...), rgpExt...), nil, nil},
		{"session-logout", "generic", nil, logoutOKXML, func(a *epp.GenericEPPAdapter) error { return a.Logout(bg()) }},
		{"session-hello", "generic", nil, greetingXML, func(a *epp.GenericEPPAdapter) error { return a.Ping(bg()) }},

		{"domain-check", "generic", nil, domainCheckNotAvailableXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CheckDomain(bg(), "taken.com"); return err }},
		{"domain-check-multi", "generic", nil, domainCheckMultipleXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.CheckDomain(bg(), "free.com", "taken.com")
			return err
		}},
		{"domain-info", "generic", nil, domainInfoResponseXML, func(a *epp.GenericEPPAdapter) error { _, err := a.InfoDomain(bg(), "example.com"); return err }},
		{"domain-create", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CreateDomain(bg(), domReq); return err }},
		{"domain-update", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateDomain(bg(), registrar.DomainUpdateRequest{
				Name: "example.com", AddNameservers: []string{"ns3.example.com"}, RemoveNameservers: []string{"ns1.example.com"},
				AddStatuses: []string{"clientHold"}, RemoveStatuses: []string{"clientUpdateProhibited"},
			})
			return err
		}},
		{"domain-update-ns-only", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateDomain(bg(), registrar.DomainUpdateRequest{Name: "example.com", AddNameservers: []string{"ns3.example.com"}})
			return err
		}},
		{"domain-delete", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { return a.DeleteDomain(bg(), "example.com") }},
		{"domain-renew", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.RenewDomain(bg(), "example.com", 2); return err }},
		{"domain-transfer-request", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.TransferDomain(bg(), registrar.DomainTransferRequest{Name: "example.com", Op: "request", AuthInfo: "secret"})
			return err
		}},
		{"domain-transfer-query", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.TransferDomain(bg(), registrar.DomainTransferRequest{Name: "example.com", Op: "query"})
			return err
		}},
		{"domain-transfer-approve", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.TransferDomain(bg(), registrar.DomainTransferRequest{Name: "example.com", Op: "approve"})
			return err
		}},

		{"contact-check", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CheckContact(bg(), "JDOE-1", "JDOE-2"); return err }},
		{"contact-info", "generic", nil, contactInfoResponseXML, func(a *epp.GenericEPPAdapter) error { _, err := a.InfoContact(bg(), "JDOE-1"); return err }},
		{"contact-create", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CreateContact(bg(), contactReq); return err }},
		{"contact-update", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateContact(bg(), registrar.ContactUpdateRequest{ID: "JDOE-1", Name: "Jane Doe", Org: "Other Inc", Email: "jane@example.com"})
			return err
		}},
		{"contact-delete", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { return a.DeleteContact(bg(), "JDOE-1") }},

		{"host-check", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.CheckHost(bg(), "ns1.example.com", "ns2.example.com")
			return err
		}},
		{"host-info", "generic", nil, hostInfoResponseXML, func(a *epp.GenericEPPAdapter) error { _, err := a.InfoHost(bg(), "ns1.example.com"); return err }},
		{"host-create", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.CreateHost(bg(), registrar.HostCreateRequest{Name: "ns1.example.com", Addrs: []string{"93.184.216.34", "2001:db8::1"}})
			return err
		}},
		{"host-update", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateHost(bg(), registrar.HostUpdateRequest{
				Name: "ns1.example.com", AddAddrs: []string{"93.184.216.35"}, RemoveAddrs: []string{"93.184.216.34"},
				AddStatuses: []string{"clientUpdateProhibited"}, RemoveStatuses: []string{"clientDeleteProhibited"},
			})
			return err
		}},
		{"host-delete", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { return a.DeleteHost(bg(), "ns1.example.com") }},

		{"poll-req", "generic", nil, pollMessageXML, func(a *epp.GenericEPPAdapter) error { _, err := a.PollRead(bg()); return err }},
		{"poll-ack", "generic", nil, successXML, func(a *epp.GenericEPPAdapter) error { return a.PollAck(bg(), "msg-001") }},

		{"secdns-create", "generic", secExt, successXML, func(a *epp.GenericEPPAdapter) error {
			r := domReq
			r.SecDNS = &registrar.SecDNSCreate{DS: []registrar.DSData{ds, ds2}, MaxSigLife: 604800}
			_, err := a.CreateDomain(bg(), r)
			return err
		}},
		{"secdns-update", "generic", secExt, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateSecDNS(bg(), registrar.SecDNSUpdate{
				Name: "example.com", Add: []registrar.DSData{ds}, Rem: []registrar.DSData{ds2}, MaxSigLife: 7200, Urgent: true,
			})
			return err
		}},
		{"secdns-update-rem-all", "generic", secExt, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateSecDNS(bg(), registrar.SecDNSUpdate{Name: "example.com", RemAll: true})
			return err
		}},

		{"rgp-restore-request", "generic", rgpExt, restoreOKXML, func(a *epp.GenericEPPAdapter) error { _, err := a.RestoreRequest(bg(), "example.com"); return err }},
		{"rgp-restore-report", "generic", rgpExt, restoreOKXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.RestoreReport(bg(), "example.com", restore)
			return err
		}},

		{"eurid-contact-create", "eurid", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			r := contactReq
			r.Extensions = map[string]any{eurid.ContactExtNS: eurid.ContactExt{Type: "billing"}}
			_, err := a.CreateContact(bg(), r)
			return err
		}},
		{"eurid-domain-create", "eurid", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CreateDomain(bg(), domReq); return err }},
		{"nicat-contact-create", "nicat", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			r := contactReq
			r.Extensions = map[string]any{nicat.VerificationNS: report}
			_, err := a.CreateContact(bg(), r)
			return err
		}},
		{"nicat-contact-update", "nicat", nil, successXML, func(a *epp.GenericEPPAdapter) error {
			_, err := a.UpdateContact(bg(), registrar.ContactUpdateRequest{ID: "NICAT-1", Extensions: map[string]any{nicat.VerificationNS: report}})
			return err
		}},
		{"nicat-contact-create-no-report", "nicat", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CreateContact(bg(), contactReq); return err }},
		{"internetx-domain-create", "internetx", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CreateDomain(bg(), domReq); return err }},
		{"internetx-contact-create", "internetx", nil, successXML, func(a *epp.GenericEPPAdapter) error { _, err := a.CreateContact(bg(), contactReq); return err }},
	}
}

func frameFile(name string) string { return "frame-" + name + ".xml" }

func writeFramesFile(t *testing.T, name, data string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(framesDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(framesDir, name), []byte(data), 0o644))
}

// TestClientFramesV14_Generate writes the corpus. It only runs under
// -update-xml-compat and must be run once against a tree equal to v1.4.0.
func TestClientFramesV14_Generate(t *testing.T) {
	if !*updateXMLCompat {
		t.Skip("generator disabled; pass -update-xml-compat to create the v1.4.0 corpus")
	}
	var index []string
	for _, c := range frameCases() {
		writeFramesFile(t, frameFile(c.name), captureFrame(t, c))
		index = append(index, c.name+"\t"+frameFile(c.name))
	}
	sort.Strings(index)
	writeFramesFile(t, "index.txt", strings.Join(index, "\n")+"\n")
}

// TestClientFramesV14_Frames compares the frame each adapter operation sends with its frozen golden.
func TestClientFramesV14_Frames(t *testing.T) {
	cases := frameCases()
	require.GreaterOrEqual(t, len(cases), 30)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join(framesDir, frameFile(c.name)))
			require.NoError(t, err, "frozen frame missing; the corpus is never regenerated")
			assert.Equal(t, string(want), captureFrame(t, c))
		})
	}
}

// frameIndexProblems reports every mismatch between the case table, the index and the directory.
func frameIndexProblems(cases []string, index map[string]string, files []string) []string {
	var problems []string
	referenced := map[string]bool{"index.txt": true}
	present := map[string]bool{}
	for _, f := range files {
		present[f] = true
	}
	for _, n := range cases {
		if _, ok := index[n]; !ok {
			problems = append(problems, "case "+n+" is not listed in index.txt")
		}
	}
	for n, f := range index {
		referenced[f] = true
		if !present[f] {
			problems = append(problems, "listed file "+f+" for "+n+" is missing")
		}
	}
	for _, f := range files {
		if !referenced[f] {
			problems = append(problems, "file "+f+" is not listed in index.txt")
		}
	}
	return problems
}

// TestClientFramesV14_Index fails on an unlisted case, an unlisted file or a listed missing file.
func TestClientFramesV14_Index(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(framesDir, "index.txt"))
	require.NoError(t, err)
	index := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.Split(line, "\t")
		require.Len(t, parts, 2, "malformed index line %q", line)
		index[parts[0]] = parts[1]
	}
	des, err := os.ReadDir(framesDir)
	require.NoError(t, err)
	var files []string
	for _, de := range des {
		files = append(files, de.Name())
	}
	var names []string
	for _, c := range frameCases() {
		names = append(names, c.name)
	}

	assert.Empty(t, frameIndexProblems(names, index, files))

	t.Run("unlisted-case-is-detected", func(t *testing.T) {
		assert.NotEmpty(t, frameIndexProblems(append(append([]string{}, names...), "domain-new-op"), index, files))
	})
	t.Run("unlisted-file-is-detected", func(t *testing.T) {
		assert.NotEmpty(t, frameIndexProblems(names, index, append(append([]string{}, files...), "frame-stray.xml")))
	})
	t.Run("listed-missing-file-is-detected", func(t *testing.T) {
		index2 := map[string]string{}
		for k, v := range index {
			index2[k] = v
		}
		index2["ghost"] = "frame-ghost.xml"
		assert.NotEmpty(t, frameIndexProblems(names, index2, files))
	})
}
