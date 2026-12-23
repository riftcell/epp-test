// Package eppxsd validates EPP frames against the embedded IANA schemas in pure Go.
// The concrete schema library sits behind the Validator interface in one backend file.
package eppxsd

// Direction says whether a frame is a client request or a server response.
type Direction string

const (
	// DirRequest marks a client request frame.
	DirRequest Direction = "request"
	// DirResponse marks a server response frame.
	DirResponse Direction = "response"
)

// Issue is one schema violation.
type Issue struct {
	Direction Direction
	Namespace string // namespace of the offending element, "" if unknown
	Element   string // local name of the offending element
	Line      int    // 0 if unknown
	Path      string // /epp/command/create/domain:create
	Reason    string // short stable text, secrets redacted
	Raw       string // full library message (log only; may contain values)
}

// Result is the outcome of validating one frame.
type Result struct {
	Issues  []Issue
	Skipped []string // namespaces skipped (no schema loaded)
}

// OK reports whether the frame is schema-valid.
func (r Result) OK() bool { return len(r.Issues) == 0 }

// Validator validates whole EPP frames. Implementations are safe for concurrent use.
type Validator interface {
	Validate(frame []byte, dir Direction) Result
	Namespaces() []string // targetNamespaces loaded
}
