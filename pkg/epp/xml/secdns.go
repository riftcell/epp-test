package xml

import xml "github.com/riftcell/epp-test/internal/xmlns"

// SecDNSDSData is one secDNS:dsData element. Field order is the RFC 5910 order.
type SecDNSDSData struct {
	KeyTag     int    `xml:"secDNS:keyTag"`
	Alg        int    `xml:"secDNS:alg"`
	DigestType int    `xml:"secDNS:digestType"`
	Digest     string `xml:"secDNS:digest"`
}

// SecDNSCreate is the secDNS:create extension payload for domain:create.
type SecDNSCreate struct {
	XMLName    xml.Name       `xml:"urn:ietf:params:xml:ns:secDNS-1.1 secDNS:create"`
	MaxSigLife int            `xml:"secDNS:maxSigLife,omitempty"`
	DSData     []SecDNSDSData `xml:"secDNS:dsData"`
}

// SecDNSRem is the secDNS:rem block; All is "true" to remove every DS record.
type SecDNSRem struct {
	All    string         `xml:"secDNS:all,omitempty"`
	DSData []SecDNSDSData `xml:"secDNS:dsData,omitempty"`
}

// SecDNSAdd is the secDNS:add block.
type SecDNSAdd struct {
	DSData []SecDNSDSData `xml:"secDNS:dsData"`
}

// SecDNSChg is the secDNS:chg block.
type SecDNSChg struct {
	MaxSigLife int `xml:"secDNS:maxSigLife,omitempty"`
}

// SecDNSUpdate is the secDNS:update extension payload. Child order is rem, add, chg.
type SecDNSUpdate struct {
	XMLName xml.Name   `xml:"urn:ietf:params:xml:ns:secDNS-1.1 secDNS:update"`
	Urgent  string     `xml:"urgent,attr,omitempty"`
	Rem     *SecDNSRem `xml:"secDNS:rem,omitempty"`
	Add     *SecDNSAdd `xml:"secDNS:add,omitempty"`
	Chg     *SecDNSChg `xml:"secDNS:chg,omitempty"`
}

// SecDNSInfData is parsed from secDNS:infData in a domain:info extension.
type SecDNSInfData struct {
	XMLName    xml.Name       `xml:"urn:ietf:params:xml:ns:secDNS-1.1 infData"`
	MaxSigLife int            `xml:"maxSigLife"`
	DSData     []SecDNSDSData `xml:"dsData"`
}
