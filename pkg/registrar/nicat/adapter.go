package nicat

import (
	"fmt"
	"time"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	"github.com/riftcell/epp-test/pkg/config"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

// Compile-time assertion: NiCATAdapter must implement registrar.Registrar.
// Embedding GenericEPPAdapter promotes all Registrar methods.
var _ registrar.Registrar = (*NiCATAdapter)(nil)

// VerificationNS is the nic.at at-ext-verification-1.0 namespace (XSD targetNamespace,
// https://github.com/nic-at/epp-verification-extension). It replaces the earlier urn:ietf guess.
const VerificationNS = "http://www.nic.at/xsd/at-ext-verification-1.0"

// VerificationReport is the client part of a nic.at verification report. Put a VerificationReport (or pointer) in
// ContactCreateRequest.Extensions[VerificationNS] or ContactUpdateRequest.Extensions[VerificationNS]; the adapter then
// sends <verification:create> or <verification:update> with one report. receivedDate and clID are server-set and
// never sent.
type VerificationReport struct {
	Result           string    // "success" or "failure"
	VerificationDate time.Time // must not be in the future
	// Method, Reference and Agent are optional; "" = omitted.
	Method, Reference, Agent string
}

// NiCATAdapter is the NiC.AT (.at) EPP registrar adapter (REG-03).
//
// It wraps GenericEPPAdapter and wires the contact create/update hooks to send
// the at-ext-verification-1.0 verification report when the request supplies one.
// The payload follows the public XSD and the mock's nicat profile
// (documentation-based, not OT&E-verified).
type NiCATAdapter struct {
	*epp.GenericEPPAdapter
}

// NewNiCATAdapter creates a NiC.AT EPP adapter with the at-ext-verification-1.0
// contact create and update hooks wired.
//
// Options are passed through to GenericEPPAdapter; unit tests use WithTLSConfig
// to inject the mock server's CA pool and client certificate.
func NewNiCATAdapter(cfg config.RegistrarConfig, opts ...epp.Option) (*NiCATAdapter, error) {
	g, err := epp.NewGenericEPPAdapter("nicat", cfg, opts...)
	if err != nil {
		return nil, fmt.Errorf("nicat adapter: %w", err)
	}
	g.OnBuildContactCreate = buildVerificationExt
	g.OnBuildContactUpdate = buildVerificationUpdateExt
	return &NiCATAdapter{g}, nil
}

// reportFrom extracts a VerificationReport from request extensions.
func reportFrom(ext map[string]any) (VerificationReport, bool) {
	switch v := ext[VerificationNS].(type) {
	case VerificationReport:
		return v, true
	case *VerificationReport:
		if v != nil {
			return *v, true
		}
	}
	return VerificationReport{}, false
}

// writeReport writes <verification:{wrapper}> containing one verification:report.
// The namespace is set through Name.Space so internal/xmlns emits the xmlns:verification declaration.
func writeReport(enc *nbioxml.Encoder, wrapper string, r VerificationReport) {
	el := func(local, text string) {
		st := nbioxml.StartElement{Name: nbioxml.Name{Local: "verification:" + local}}
		_ = enc.EncodeToken(st)                     //nolint:errcheck // hook writes to in-memory encoder; errors are deferred to enc.Flush(), see CONVENTIONS.md §3
		_ = enc.EncodeToken(nbioxml.CharData(text)) //nolint:errcheck // see above
		_ = enc.EncodeToken(st.End())               //nolint:errcheck // see above
	}
	root := nbioxml.StartElement{Name: nbioxml.Name{Space: VerificationNS, Local: "verification:" + wrapper}}
	report := nbioxml.StartElement{Name: nbioxml.Name{Local: "verification:report"}}
	_ = enc.EncodeToken(root)   //nolint:errcheck // see above
	_ = enc.EncodeToken(report) //nolint:errcheck // see above
	el("result", r.Result)
	el("verificationDate", r.VerificationDate.UTC().Format(time.RFC3339))
	if r.Method != "" {
		el("method", r.Method)
	}
	if r.Reference != "" {
		el("reference", r.Reference)
	}
	if r.Agent != "" {
		el("agent", r.Agent)
	}
	_ = enc.EncodeToken(report.End()) //nolint:errcheck // see above
	_ = enc.EncodeToken(root.End())   //nolint:errcheck // see above
	_ = enc.Flush()                   //nolint:errcheck // hook best-effort flush; calling adapter propagates any XML error via Encode result
}

// buildVerificationExt is the OnBuildContactCreate hook: it writes verification:create
// only when the request carries a VerificationReport under VerificationNS.
func buildVerificationExt(req registrar.ContactCreateRequest, enc *nbioxml.Encoder) {
	if r, ok := reportFrom(req.Extensions); ok {
		writeReport(enc, "create", r)
	}
}

// buildVerificationUpdateExt is the OnBuildContactUpdate hook: it writes verification:update
// only when the request carries a VerificationReport under VerificationNS.
func buildVerificationUpdateExt(req registrar.ContactUpdateRequest, enc *nbioxml.Encoder) {
	if r, ok := reportFrom(req.Extensions); ok {
		writeReport(enc, "update", r)
	}
}
