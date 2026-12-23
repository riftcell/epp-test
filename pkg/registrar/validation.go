package registrar

import "fmt"

// ValidateMode selects how schema violations are handled for one direction.
type ValidateMode string

const (
	// ValidateOff disables validation for the direction (also the empty value
	// when no Validation is configured at all).
	ValidateOff ValidateMode = "off"
	// ValidateWarn reports violations through a callback and carries on.
	ValidateWarn ValidateMode = "warn"
	// ValidateReject turns violations into a *SchemaError.
	ValidateReject ValidateMode = "reject"
)

// Validation configures XSD validation of outgoing requests and incoming
// responses. An enabled Validation with an empty direction means warn for that
// direction; the explicit value "off" disables it.
type Validation struct {
	Requests  ValidateMode
	Responses ValidateMode
}

// SchemaError reports a schema violation in an EPP frame. It is distinct from
// *EPPError, which carries a server result code.
type SchemaError struct {
	// Direction is "request" or "response".
	Direction string
	// Namespace is the namespace of the offending element, if known.
	Namespace string
	// Element is the local name of the offending element.
	Element string
	// Reason is a short, secret-redacted description (no pw/authInfo values).
	Reason string
}

// Error implements the error interface.
func (e *SchemaError) Error() string {
	return fmt.Sprintf("epp schema %s: %s: %s", e.Direction, e.Element, e.Reason)
}

// Validatable is implemented by registrars that can validate frames; the
// scenario runner applies a scenario spec through it. SetValidation returns a
// function that restores the previous configuration.
type Validatable interface {
	SetValidation(v Validation, onWarn func(*SchemaError)) (restore func())
}
