package xml

import xml "github.com/riftcell/epp-test/internal/xmlns"

// RGPStatement is one rgp:statement element.
type RGPStatement struct {
	Lang  string `xml:"lang,attr"`
	Value string `xml:",chardata"`
}

// RGPReport is the rgp:report block. Field order is the RFC 3915 order.
type RGPReport struct {
	PreData    string         `xml:"rgp:preData"`
	PostData   string         `xml:"rgp:postData"`
	DelTime    string         `xml:"rgp:delTime"`
	ResTime    string         `xml:"rgp:resTime"`
	ResReason  string         `xml:"rgp:resReason"`
	Statements []RGPStatement `xml:"rgp:statement"`
	Other      string         `xml:"rgp:other,omitempty"`
}

// RGPRestore is the rgp:restore element; Op is "request" or "report".
type RGPRestore struct {
	Op     string     `xml:"op,attr"`
	Report *RGPReport `xml:"rgp:report,omitempty"`
}

// RGPUpdate is the rgp:update extension payload for domain:update.
type RGPUpdate struct {
	XMLName xml.Name   `xml:"urn:ietf:params:xml:ns:rgp-1.0 rgp:update"`
	Restore RGPRestore `xml:"rgp:restore"`
}

// RGPStatus is one rgp:rgpStatus element.
type RGPStatus struct {
	S string `xml:"s,attr"`
}

// RGPInfData is parsed from rgp:infData in a domain:info extension.
type RGPInfData struct {
	XMLName  xml.Name    `xml:"urn:ietf:params:xml:ns:rgp-1.0 infData"`
	Statuses []RGPStatus `xml:"rgpStatus"`
}

// RGPUpData is parsed from rgp:upData in a restore response extension.
type RGPUpData struct {
	XMLName  xml.Name    `xml:"urn:ietf:params:xml:ns:rgp-1.0 upData"`
	Statuses []RGPStatus `xml:"rgpStatus"`
}
