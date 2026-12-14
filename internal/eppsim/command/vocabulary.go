// Package command classifies inbound EPP frames by namespace URI and applies structural input guards.
// It is pure and stdlib-only so it can be fuzzed in isolation.
package command

// Object namespace URIs (RFC 5731, 5733, 5732). Classification keys on these,
// never on the prefix, because clients choose prefixes freely.
const (
	NSDomain  = "urn:ietf:params:xml:ns:domain-1.0"
	NSContact = "urn:ietf:params:xml:ns:contact-1.0"
	NSHost    = "urn:ietf:params:xml:ns:host-1.0"
)

// Extension namespace URIs (RFC 5910, RFC 4310, RFC 3915).
const (
	NSSecDNS   = "urn:ietf:params:xml:ns:secDNS-1.1"
	NSSecDNS10 = "urn:ietf:params:xml:ns:secDNS-1.0" // RFC 4310; unsupported (D-18)
	NSRGP      = "urn:ietf:params:xml:ns:rgp-1.0"
)

var objects = []string{"domain", "contact", "host"}

var objectOps = []string{"check", "info", "create", "update", "delete", "renew", "transfer"}

// CommandNames returns the 22 fault-injectable command names in a fixed order:
// every object:op pair per object, then "poll". The slice is a fresh copy.
// Keep in sync with the copy in pkg/fault.
func CommandNames() []string {
	names := make([]string, 0, len(objects)*len(objectOps)+1)
	for _, obj := range objects {
		for _, op := range objectOps {
			names = append(names, obj+":"+op)
		}
	}
	return append(names, "poll")
}

// IsCommandName reports whether name is one of CommandNames. Session commands
// (login, logout, hello) are deliberately excluded.
func IsCommandName(name string) bool {
	for _, n := range CommandNames() {
		if n == name {
			return true
		}
	}
	return false
}

// ObjectFromURI maps an object namespace URI to "domain", "contact" or "host",
// or "" when the URI is not an object namespace.
func ObjectFromURI(uri string) string {
	switch uri {
	case NSDomain:
		return "domain"
	case NSContact:
		return "contact"
	case NSHost:
		return "host"
	}
	return ""
}

// TargetLocal returns the local element name carrying a check target for obj:
// "name" for domain and host, "id" for contact, "" otherwise.
func TargetLocal(obj string) string {
	switch obj {
	case "domain", "host":
		return "name"
	case "contact":
		return "id"
	}
	return ""
}

func objectURI(obj string) string {
	switch obj {
	case "domain":
		return NSDomain
	case "contact":
		return NSContact
	case "host":
		return NSHost
	}
	return ""
}

func isObjectOp(op string) bool {
	for _, o := range objectOps {
		if o == op {
			return true
		}
	}
	return false
}

// IsObjectOp reports whether op is one of the seven object operations (check, info, create, update, delete, renew, transfer).
func IsObjectOp(op string) bool { return isObjectOp(op) }
