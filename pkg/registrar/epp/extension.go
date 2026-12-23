package epp

import (
	"bytes"
	"fmt"
	"strings"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
	"github.com/riftcell/epp-test/pkg/registrar"
)

// responseExtension is a synthetic wrapper around the sibling roots found in
// a response <epp:extension>. Matching is namespace-qualified.
type responseExtension struct {
	SecDNS *eppxml.SecDNSInfData `xml:"urn:ietf:params:xml:ns:secDNS-1.1 infData"`
	RGP    *eppxml.RGPInfData    `xml:"urn:ietf:params:xml:ns:rgp-1.0 infData"`
	Up     *eppxml.RGPUpData     `xml:"urn:ietf:params:xml:ns:rgp-1.0 upData"`
}

// parseResponseExtension extracts secDNS:infData, rgp:infData and rgp:upData
// from the raw inner XML of a response extension. It returns zero values when
// raw is nil or empty. Siblings may appear in any order.
//
// Namespace prefixes declared on an ancestor outside raw.Inner (root-level
// declarations) are not visible to the wrapper; in that case the qualified
// match finds nothing and we retry with a lenient local-name match. The
// retry is intentionally small and only runs when "infData"/"upData" text is
// present but nothing matched.
func parseResponseExtension(raw *eppxml.RawExtension) (*registrar.SecDNSInfo, []string, []string, error) {
	if raw == nil || len(bytes.TrimSpace(raw.Inner)) == 0 {
		return nil, nil, nil, nil
	}
	var ext responseExtension
	wrapped := append(append([]byte("<x>"), raw.Inner...), []byte("</x>")...)
	if err := nbioxml.Unmarshal(wrapped, &ext); err != nil {
		return nil, nil, nil, fmt.Errorf("unmarshal extension: %w", err)
	}
	if ext.SecDNS == nil && ext.RGP == nil && ext.Up == nil {
		inner := string(raw.Inner)
		if strings.Contains(inner, "infData") || strings.Contains(inner, "upData") {
			if err := lenientExtension(wrapped, &ext); err != nil {
				return nil, nil, nil, err
			}
		}
	}

	var sec *registrar.SecDNSInfo
	if ext.SecDNS != nil {
		sec = &registrar.SecDNSInfo{MaxSigLife: ext.SecDNS.MaxSigLife}
		for _, d := range ext.SecDNS.DSData {
			sec.DS = append(sec.DS, registrar.DSData{
				KeyTag: d.KeyTag, Alg: d.Alg, DigestType: d.DigestType, Digest: d.Digest,
			})
		}
	}
	var rgp, up []string
	if ext.RGP != nil {
		for _, s := range ext.RGP.Statuses {
			rgp = append(rgp, s.S)
		}
	}
	if ext.Up != nil {
		for _, s := range ext.Up.Statuses {
			up = append(up, s.S)
		}
	}
	return sec, rgp, up, nil
}

// lenientExtension decodes infData/upData by local name, ignoring namespaces.
// It only matters when a prefix is declared above the wrapper element.
func lenientExtension(wrapped []byte, ext *responseExtension) error {
	dec := nbioxml.NewDecoder(bytes.NewReader(wrapped))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil //nolint:nilerr // end of input or malformed tail: keep what was parsed
		}
		se, ok := tok.(nbioxml.StartElement)
		if !ok || (se.Name.Local != "infData" && se.Name.Local != "upData") {
			continue
		}
		var v struct {
			MaxSigLife int                   `xml:"maxSigLife"`
			DSData     []eppxml.SecDNSDSData `xml:"dsData"`
			Statuses   []eppxml.RGPStatus    `xml:"rgpStatus"`
		}
		if err := dec.DecodeElement(&v, &se); err != nil {
			continue
		}
		switch {
		case se.Name.Local == "upData":
			ext.Up = &eppxml.RGPUpData{Statuses: v.Statuses}
		case len(v.Statuses) > 0:
			ext.RGP = &eppxml.RGPInfData{Statuses: v.Statuses}
		default:
			ext.SecDNS = &eppxml.SecDNSInfData{MaxSigLife: v.MaxSigLife, DSData: v.DSData}
		}
	}
}
