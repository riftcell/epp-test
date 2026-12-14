package command

// NSNicatVerification is the nic.at at-ext-verification-1.0 XSD targetNamespace (nicat profile, Phase 15). The XSD
// is not vendored (no licence); this package implements the documented facts only.
const NSNicatVerification = "http://www.nic.at/xsd/at-ext-verification-1.0"

// VerificationCreateUpdate is the <verification:create> or <verification:update> element.
type VerificationCreateUpdate struct {
	Reports []VerificationReport `xml:"http://www.nic.at/xsd/at-ext-verification-1.0 report"`
}

// VerificationReport is one <verification:report> as sent.
type VerificationReport struct {
	ReceivedDate     string  `xml:"receivedDate,attr"`
	ClID             string  `xml:"clID,attr"`
	Result           string  `xml:"http://www.nic.at/xsd/at-ext-verification-1.0 result"`
	VerificationDate *string `xml:"http://www.nic.at/xsd/at-ext-verification-1.0 verificationDate"`
	Method           *string `xml:"http://www.nic.at/xsd/at-ext-verification-1.0 method"`
	Reference        *string `xml:"http://www.nic.at/xsd/at-ext-verification-1.0 reference"`
	Agent            *string `xml:"http://www.nic.at/xsd/at-ext-verification-1.0 agent"`
}

func (v *VerificationCreateUpdate) normalise() {
	for i := range v.Reports {
		r := &v.Reports[i]
		trim(&r.ReceivedDate)
		trim(&r.ClID)
		trim(&r.Result)
		trimPtr(r.VerificationDate)
		trimPtr(r.Method)
		trimPtr(r.Reference)
		trimPtr(r.Agent)
	}
}
