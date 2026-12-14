package command

// NSFee is the RFC 8748 fee extension namespace as published in InterNetX's schema set (internetx profile).
const NSFee = "urn:ietf:params:xml:ns:epp:fee-1.0"

// FeeCheck is the <fee:check> element of a domain check.
type FeeCheck struct {
	Currency string       `xml:"urn:ietf:params:xml:ns:epp:fee-1.0 currency"`
	Commands []FeeCommand `xml:"urn:ietf:params:xml:ns:epp:fee-1.0 command"`
}

// FeeCommand is one <fee:command> of a fee check.
type FeeCommand struct {
	Name     string     `xml:"name,attr"`
	Phase    string     `xml:"phase,attr"`
	Subphase string     `xml:"subphase,attr"`
	Period   *FeePeriod `xml:"urn:ietf:params:xml:ns:epp:fee-1.0 period"`
}

// FeePeriod is a <fee:period unit="y|m">N</fee:period>. The value arrives as a string.
type FeePeriod struct {
	Unit  string `xml:"unit,attr"`
	Value string `xml:",chardata"`
}

func (f *FeeCheck) normalise() {
	trim(&f.Currency)
	for i := range f.Commands {
		c := &f.Commands[i]
		trim(&c.Name)
		trim(&c.Phase)
		trim(&c.Subphase)
		if c.Period != nil {
			trim(&c.Period.Unit)
			trim(&c.Period.Value)
		}
	}
}
