package command

// NSEuridContactExt is the eurid profile's contact-ext-1.3 namespace. It mirrors pkg/registrar/eurid (urn:ietf form,
// user ruling); EURid's real namespace is unverified (ledger rule eurid.namespace.form, guess).
const NSEuridContactExt = "urn:ietf:params:xml:ns:contact-ext-1.3"

// EuridContactExtCreate is <contact-ext:create>; only type is read.
type EuridContactExtCreate struct {
	Type *string `xml:"type"`
}

func (c *EuridContactExtCreate) normalise() { trimPtr(c.Type) }

// NSEuridDomainExt is the eurid profile's canonical domain-ext namespace (aliases are resolved by the profile).
const NSEuridDomainExt = "urn:ietf:params:xml:ns:domain-ext-2.4"

// EuridDomainDelete is <domain-ext:delete>: either a schedule with a delDate or a cancel marker.
type EuridDomainDelete struct {
	Schedule *struct {
		DelDate *string `xml:"delDate"`
	} `xml:"schedule"`
	Cancel *struct{} `xml:"cancel"`
}

func (d *EuridDomainDelete) normalise() {
	if d.Schedule != nil {
		trimPtr(d.Schedule.DelDate)
	}
}
