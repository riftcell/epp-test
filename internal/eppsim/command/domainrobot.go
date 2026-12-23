package command

import "encoding/xml"

// NSDomainrobot is InterNetX's domainrobot ext-1.0 namespace (ext_domainrobot.xsd; internetx profile).
const NSDomainrobot = "urn:org:domainrobot:ns:ext-1.0"

// DomainrobotContact is <domainrobot:contact>. Every child is optional in the XSD; the profile reads only strict.
type DomainrobotContact struct {
	Strict *string `xml:"urn:org:domainrobot:ns:ext-1.0 strict"`
}

func (c *DomainrobotContact) normalise() { trimPtr(c.Strict) }

// DomainrobotTransferContact is one domainrobot:contact child of domaintransfer (domain:contactType).
type DomainrobotTransferContact struct {
	Type string `xml:"type,attr"`
	ID   string `xml:",chardata"`
}

// DomainrobotTransfer is <domainrobot:domaintransfer> (ext_domainrobot.xsd domainTransferType: ns?, registrant?,
// contact*, nsEntry*). Repeated fields are slices so duplicates of the single-occurrence children are detectable;
// Extra holds unexpected child elements and Text unexpected character data.
type DomainrobotTransfer struct {
	Text       string                       `xml:",chardata"`
	NS         []DomainNS                   `xml:"urn:org:domainrobot:ns:ext-1.0 ns"`
	Registrant []string                     `xml:"urn:org:domainrobot:ns:ext-1.0 registrant"`
	Contact    []DomainrobotTransferContact `xml:"urn:org:domainrobot:ns:ext-1.0 contact"`
	NSEntry    []string                     `xml:"urn:org:domainrobot:ns:ext-1.0 nsEntry"`
	Extra      []struct {
		XMLName xml.Name
	} `xml:",any"`
}

func (t *DomainrobotTransfer) normalise() {
	trim(&t.Text)
	for i := range t.NS {
		t.NS[i].normalise()
	}
	for i := range t.Registrant {
		trim(&t.Registrant[i])
	}
	for i := range t.Contact {
		trim(&t.Contact[i].Type)
		trim(&t.Contact[i].ID)
	}
	for i := range t.NSEntry {
		trim(&t.NSEntry[i])
	}
}

// DomainrobotDomain is <domainrobot:domain>; the profile reads only nackReason (other children are ignored).
type DomainrobotDomain struct {
	NackReason *string `xml:"urn:org:domainrobot:ns:ext-1.0 nackReason"`
}

func (d *DomainrobotDomain) normalise() { trimPtr(d.NackReason) }
