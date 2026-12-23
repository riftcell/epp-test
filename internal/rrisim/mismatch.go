package rrisim

import (
	"strings"

	"golang.org/x/net/idna"
)

// MismatchName returns the name reported when a mismatch fault is active.
func MismatchName(name string) string { return "mismatch-" + name }

// ApplyMismatch swaps the name in successful CHECK/INFO responses. Everything
// else is returned unchanged. The input is never mutated.
func ApplyMismatch(action string, resp Response) Response {
	a := strings.ToUpper(action)
	if (a != "CHECK" && a != "INFO") || !resp.Succeeded() {
		return resp
	}
	fields := append([]KV(nil), resp.Fields...)
	idx := func(k string) int {
		for i, f := range fields {
			if f.Key == k {
				return i
			}
		}
		return -1
	}
	if i := idx("Domain"); i >= 0 {
		sw := MismatchName(fields[i].Value)
		fields[i].Value = sw
		if j := idx("Domain-Ace"); j >= 0 {
			ace, err := idna.Lookup.ToASCII(sw)
			if err != nil {
				ace = sw
			}
			fields[j].Value = ace
		}
	} else if i := idx("Handle"); i >= 0 {
		fields[i].Value = MismatchName(fields[i].Value)
	} else {
		return resp
	}
	resp.Fields = fields
	return resp
}
