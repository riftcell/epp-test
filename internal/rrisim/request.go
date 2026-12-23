package rrisim

import "strings"

// Request is a parsed RRI command as seen by the registry.
type Request struct {
	Fields map[string][]string // ParseKV result, lower-case keys
	RegAcc string              // authenticated caller
	CTID   string
}

func (q Request) all(k string) []string { return q.Fields[strings.ToLower(k)] }

// first returns the first value for k, trimmed, or "" when absent.
func (q Request) first(k string) string {
	v := q.all(k)
	if len(v) == 0 {
		return ""
	}
	return strings.TrimSpace(v[0])
}

func withCTID(q Request, r Response) Response {
	if q.CTID != "" {
		r.CTID = q.CTID
	}
	return r
}
