package command

// NSDomainrobot is InterNetX's domainrobot ext-1.0 namespace (ext_domainrobot.xsd; internetx profile).
const NSDomainrobot = "urn:org:domainrobot:ns:ext-1.0"

// DomainrobotContact is <domainrobot:contact>. Every child is optional in the XSD; the profile reads only strict.
type DomainrobotContact struct {
	Strict *string `xml:"urn:org:domainrobot:ns:ext-1.0 strict"`
}

func (c *DomainrobotContact) normalise() { trimPtr(c.Strict) }
