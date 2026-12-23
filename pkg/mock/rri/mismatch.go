package rri

import (
	"strings"
)

// mismatchPrefix is prepended to names rewritten by a mismatch fault.
const mismatchPrefix = "mismatch-"

// MismatchScripted rewrites the name lines of a scripted CHECK or INFO response so the client sees a different
// object than it asked for. fields is the parsed request (see ParseKV). Lines `Domain:`, `Domain-Ace:` and
// `Handle:` get the value prefixed with "mismatch-". When the response has none of them and appendIfAbsent is true,
// the lines are appended from the request fields. Other actions and other lines are returned byte-identical.
func MismatchScripted(fields map[string][]string, resp []byte, appendIfAbsent bool) []byte {
	action := strings.ToUpper(firstField(fields, "action"))
	if action != "CHECK" && action != "INFO" {
		return resp
	}
	lines := strings.SplitAfter(string(resp), "\n")
	found := false
	for i, ln := range lines {
		key, val, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "domain", "domain-ace", "handle":
		default:
			continue
		}
		body := strings.TrimRight(val, "\r\n")
		tail := val[len(body):]
		lead := body[:len(body)-len(strings.TrimLeft(body, " \t"))]
		name := strings.TrimLeft(body, " \t")
		lines[i] = key + ":" + lead + mismatchPrefix + name + tail
		found = true
	}
	if found {
		return []byte(strings.Join(lines, ""))
	}
	if !appendIfAbsent {
		return resp
	}
	out := string(resp)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	switch {
	case firstField(fields, "domain") != "":
		d := firstField(fields, "domain")
		ace := firstField(fields, "domain-ace")
		if ace == "" {
			ace = d
		}
		out += "Domain: " + mismatchPrefix + d + "\nDomain-Ace: " + mismatchPrefix + ace + "\n"
	case firstField(fields, "handle") != "":
		out += "Handle: " + mismatchPrefix + firstField(fields, "handle") + "\n"
	default:
		return resp
	}
	return []byte(out)
}
