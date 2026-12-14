package command

// NSEuridContactExt is the eurid profile's contact-ext-1.3 namespace. It mirrors pkg/registrar/eurid (urn:ietf form,
// user ruling); EURid's real namespace is unverified (ledger rule eurid.namespace.form, guess).
const NSEuridContactExt = "urn:ietf:params:xml:ns:contact-ext-1.3"

// EuridContactExtCreate is <contact-ext:create>; only type is read.
type EuridContactExtCreate struct {
	Type *string `xml:"urn:ietf:params:xml:ns:contact-ext-1.3 type"`
}

func (c *EuridContactExtCreate) normalise() { trimPtr(c.Type) }
