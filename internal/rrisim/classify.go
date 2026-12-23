package rrisim

import "strings"

func fieldFirst(fields map[string][]string, k string) string {
	if v := fields[k]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// entityOf returns "contact" or "domain" from the object field, falling back
// to handle/domain presence.
func entityOf(fields map[string][]string) string {
	e := strings.ToLower(fieldFirst(fields, "object"))
	if e == "" {
		e = strings.ToLower(fieldFirst(fields, "entity"))
	}
	switch e {
	case "contact", "domain":
		return e
	}
	if fieldFirst(fields, "handle") != "" && fieldFirst(fields, "domain") == "" {
		return "contact"
	}
	return "domain"
}

// ClassifyCommand maps a parsed request to the pkg/fault command name
// (for example "domain:create"); it returns "" for actions that have no
// fault-engine name (CHHOLDER, RESTORE, LOGIN, LOGOUT and the rest).
func ClassifyCommand(fields map[string][]string) string {
	switch strings.ToUpper(fieldFirst(fields, "action")) {
	case "CHECK":
		return entityOf(fields) + ":check"
	case "INFO":
		return entityOf(fields) + ":info"
	case "CREATE":
		return entityOf(fields) + ":create"
	case "UPDATE":
		return entityOf(fields) + ":update"
	case "DELETE":
		return entityOf(fields) + ":delete"
	}
	return ""
}
