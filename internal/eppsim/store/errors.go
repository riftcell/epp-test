package store

// Kind classifies a store failure; package eppsim maps it to a result code.
type Kind int

// Store error kinds. The code numbers in comments are documentation only.
const (
	KindExists          Kind = iota + 1 // object already exists (2302)
	KindNotFound                        // object does not exist (2303)
	KindNotSponsor                      // caller is not the sponsoring registrar (2201)
	KindMissing                         // required parameter missing (2003)
	KindSyntax                          // parameter value syntax error (2005)
	KindCommandSyntax                   // command syntax error (2001)
	KindRange                           // parameter value range error (2004)
	KindPolicy                          // parameter value policy error (2306)
	KindAssociation                     // association prohibits operation (2305)
	KindAuthInfo                        // invalid authorization information (2202)
	KindLimit                           // registry object limit reached (2400)
	KindProhibited                      // object status prohibits operation (2304)
	KindUnimplemented                   // unimplemented option, e.g. hostAttr (2102)
	KindNotEligible                     // object is not eligible for transfer, e.g. own domain (2106)
	KindPendingTransfer                 // object pending transfer (2300)
	KindNotPending                      // object not pending transfer (2301)
)

// Error is a store failure. Value is the offending item, Reason the explanation; both feed extValue.
type Error struct {
	Kind          Kind
	Value, Reason string
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Reason + ": " + e.Value }

func errf(k Kind, value, reason string) *Error {
	return &Error{Kind: k, Value: value, Reason: reason}
}
