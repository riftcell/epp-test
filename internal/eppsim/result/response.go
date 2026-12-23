package result

import (
	"encoding/xml"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxDetailLen is the maximum byte length of extValue value and reason text.
const MaxDetailLen = 128

// Spec describes one stateful response.
type Spec struct {
	// Code selects the result code and message; unknown codes render as 2400.
	Code Code
	// Msg overrides the table message when non-empty (fixture shorthand, Phase 14 D-05). It is plain text and is
	// escaped with xml.EscapeText. Empty keeps the table message, so existing responses are byte-identical.
	Msg string
	// ClTRID is the DECODED client transaction id. It is escaped here with
	// xml.EscapeText only and never decoded again, so "a&amp;b" stays literal.
	// Empty means not sent: no clTRID element is emitted.
	ClTRID string
	// SvTRID is the server transaction id, supplied by the caller.
	SvTRID string
	// Value is the offending item for extValue/value (plain text).
	Value string
	// Reason is the human-readable reason; extValue is emitted only when set.
	Reason string
	// ResData is trusted, pre-built XML placed inside resData; empty means none.
	ResData string
	// MsgQ is a trusted, pre-built <msgQ .../> element placed between </result> and <resData>
	// (RFC 5730 §2.6 order: result, msgQ, resData, extension, trID). Empty means none.
	MsgQ string
	// Ext is trusted, pre-built XML placed inside <extension> after resData and before trID
	// (RFC 5730 §2.6 order: result, msgQ, resData, extension, trID). Empty means none.
	Ext string
}

func escape(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

func capDetail(v string) string {
	if len(v) <= MaxDetailLen {
		return v
	}
	n := MaxDetailLen
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n]
}

// Build renders the response envelope for s. Code comes only from the table;
// the message comes from the table unless Spec.Msg is set.
func Build(s Spec) []byte {
	e, ok := Lookup(s.Code)
	if !ok {
		e, _ = Lookup(CodeCommandFailed)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="no"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="`)
	b.WriteString(strconv.Itoa(int(e.Code)))
	b.WriteString(`"><msg>`)
	msg := e.Msg
	if s.Msg != "" {
		msg = s.Msg
	}
	b.WriteString(escape(msg))
	b.WriteString(`</msg>`)
	if s.Reason != "" {
		// RFC 5730 requires an element child inside <value>. The offending text is kept inside an
		// <epp:undef> element: the schema's value wildcard accepts it and it is not an object element.
		b.WriteString(`<extValue><value xmlns:epp="urn:ietf:params:xml:ns:epp-1.0">`)
		if v := capDetail(s.Value); v != "" {
			b.WriteString(`<epp:undef>` + escape(v) + `</epp:undef>`)
		} else {
			b.WriteString(`<epp:undef/>`)
		}
		b.WriteString(`</value><reason>`)
		b.WriteString(escape(capDetail(s.Reason)))
		b.WriteString(`</reason></extValue>`)
	}
	b.WriteString(`</result>`)
	if s.MsgQ != "" {
		b.WriteString(s.MsgQ)
	}
	if s.ResData != "" {
		b.WriteString(`<resData>` + s.ResData + `</resData>`)
	}
	if s.Ext != "" {
		b.WriteString(`<extension>` + s.Ext + `</extension>`)
	}
	b.WriteString(`<trID>`)
	if s.ClTRID != "" {
		b.WriteString(`<clTRID>` + escape(s.ClTRID) + `</clTRID>`)
	}
	b.WriteString(`<svTRID>` + escape(s.SvTRID) + `</svTRID></trID></response></epp>`)
	return []byte(b.String())
}
