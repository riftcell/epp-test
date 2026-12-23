package eurid

import (
	"fmt"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	"github.com/riftcell/epp-test/pkg/config"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

// Compile-time assertion: EURidAdapter must implement registrar.Registrar.
// Embedding GenericEPPAdapter promotes all Registrar methods.
var _ registrar.Registrar = (*EURidAdapter)(nil)

// EURid extension namespace URIs (D-08, REG-04).
// Five namespaces are known from REQUIREMENTS.md; OT&E discovery will populate
// real field content without changing the hook API.
const (
	contactExtNS = "urn:ietf:params:xml:ns:contact-ext-1.3" // contact-ext-1.3
	domainExtNS  = "urn:ietf:params:xml:ns:domain-ext-2.4"  // domain-ext-2.4
	nsgroupNS    = "urn:ietf:params:xml:ns:nsgroup-1.1"     // nsgroup-1.1
	homoglyphNS  = "urn:ietf:params:xml:ns:homoglyph-1.0"   // homoglyph-1.0
	dnsQualityNS = "urn:ietf:params:xml:ns:dnsQuality-2.0"  // dnsQuality-2.0
)

// ContactExtNS is the contact-ext-1.3 namespace; key for ContactCreateRequest.Extensions.
const ContactExtNS = contactExtNS

// ExtensionURIs returns the five EURid extension namespaces this adapter declares, in a stable order.
func ExtensionURIs() []string {
	return []string{contactExtNS, domainExtNS, nsgroupNS, homoglyphNS, dnsQualityNS}
}

// ContactExt carries contact-ext-1.3 values: put it (or a pointer) in ContactCreateRequest.Extensions[ContactExtNS].
type ContactExt struct {
	Type string // registrant (default), billing, tech or onsite
}

// EURidAdapter is the EURid (.eu) EPP registrar adapter (REG-04).
//
// It wraps GenericEPPAdapter and wires stub hooks for EURid's five extension
// namespaces. The hooks are STUBS for Phase 3 — OT&E discovery will fill
// real field content without changing the hook API (D-08).
type EURidAdapter struct {
	*epp.GenericEPPAdapter
}

// NewEURidAdapter creates a EURid EPP adapter with stub hooks for all five
// EURid extension namespaces wired.
//
// Options are passed through to GenericEPPAdapter — unit tests use WithTLSConfig
// to inject the mock server's CA pool and client certificate.
func NewEURidAdapter(cfg config.RegistrarConfig, opts ...epp.Option) (*EURidAdapter, error) {
	g, err := epp.NewGenericEPPAdapter("eurid", cfg, opts...)
	if err != nil {
		return nil, fmt.Errorf("eurid adapter: %w", err)
	}
	g.OnBuildContactCreate = buildContactExt // contact-ext-1.3 (stub)
	g.OnBuildDomainCreate = buildDomainExt   // domain-ext-2.4 + nsgroup-1.1 (stub)
	g.OnParseDomainInfo = parseDomainExt     // homoglyph-1.0 + dnsQuality-2.0 (stub)
	return &EURidAdapter{g}, nil
}

// buildContactExt is the OnBuildContactCreate hook for EURid.
//
// It writes contact-ext:create with a contact-ext:type taken from
// Extensions[ContactExtNS] (ContactExt value or pointer), defaulting to
// registrant. The prefix is declared via Name.Space so internal/xmlns emits a correct
// xmlns:contact-ext attribute. Shape follows the mock's eurid profile
// (documentation-based, not OT&E-verified).
func buildContactExt(req registrar.ContactCreateRequest, enc *nbioxml.Encoder) {
	typ := "registrant"
	switch v := req.Extensions[ContactExtNS].(type) {
	case ContactExt:
		if v.Type != "" {
			typ = v.Type
		}
	case *ContactExt:
		if v != nil && v.Type != "" {
			typ = v.Type
		}
	}

	root := nbioxml.StartElement{Name: nbioxml.Name{Space: contactExtNS, Local: "contact-ext:create"}}
	typeEl := nbioxml.StartElement{Name: nbioxml.Name{Local: "contact-ext:type"}}
	_ = enc.EncodeToken(root)                  //nolint:errcheck // hook writes to in-memory encoder; errors are deferred to enc.Flush(), see CONVENTIONS.md §3
	_ = enc.EncodeToken(typeEl)                //nolint:errcheck // see above
	_ = enc.EncodeToken(nbioxml.CharData(typ)) //nolint:errcheck // see above
	_ = enc.EncodeToken(typeEl.End())          //nolint:errcheck // see above
	_ = enc.EncodeToken(root.End())            //nolint:errcheck // see above
	_ = enc.Flush()                            //nolint:errcheck // hook best-effort flush; calling adapter propagates any XML error via Encode result
}

// buildDomainExt is the OnBuildDomainCreate hook for EURid.
//
// Phase 3 stub: writes self-closing stub elements for domain-ext-2.4 and
// nsgroup-1.1 namespaces. Real field content (e.g., registrantType, nsgroup
// handles) is populated from OT&E discovery (REG-04).
func buildDomainExt(req registrar.DomainCreateRequest, enc *nbioxml.Encoder) {
	// req fields will be read by the real implementation; unused in this stub.
	_ = req

	// domain-ext-2.4 stub element.
	domStart := nbioxml.StartElement{
		Name: nbioxml.Name{Space: domainExtNS, Local: "domain-ext:create"},
	}
	_ = enc.EncodeToken(domStart)       //nolint:errcheck // hook writes to in-memory encoder; errors are deferred to enc.Flush(), see CONVENTIONS.md §3
	_ = enc.EncodeToken(domStart.End()) //nolint:errcheck // hook writes to in-memory encoder; errors are deferred to enc.Flush(), see CONVENTIONS.md §3

	// nsgroup-1.1 stub element.
	nsgStart := nbioxml.StartElement{
		Name: nbioxml.Name{Space: nsgroupNS, Local: "nsgroup:create"},
	}
	_ = enc.EncodeToken(nsgStart)       //nolint:errcheck // hook writes to in-memory encoder; errors are deferred to enc.Flush(), see CONVENTIONS.md §3
	_ = enc.EncodeToken(nsgStart.End()) //nolint:errcheck // hook writes to in-memory encoder; errors are deferred to enc.Flush(), see CONVENTIONS.md §3

	_ = enc.Flush() //nolint:errcheck // hook best-effort flush; calling adapter propagates any XML error via Encode result
}

// parseDomainExt is the OnParseDomainInfo hook for EURid.
//
// Phase 3 stub: leaves result.Extensions as-is. Real field content
// (homoglyph group info from homoglyph-1.0, DNS quality metrics from
// dnsQuality-2.0) is populated from OT&E discovery (REG-04).
//
// Namespaces parsed by the real implementation:
//   - homoglyph-1.0  (urn:ietf:params:xml:ns:homoglyph-1.0)
//   - dnsQuality-2.0 (urn:ietf:params:xml:ns:dnsQuality-2.0)
func parseDomainExt(raw []byte, result *registrar.DomainResult) {
	// raw bytes will be parsed by the real implementation to populate
	// result.Extensions with homoglyph and DNS quality fields.
	_ = raw
	// Stub: leave result.Extensions unchanged; an empty map is acceptable.
	if result.Extensions == nil {
		result.Extensions = map[string]any{}
	}
}
