// Package result holds the single RFC 5730 result-code table and the stateful response builder. Every stateful response takes its code and message from here (Phase 8 D-19).
package result

import (
	"strconv"
	"strings"
)

// Code is an RFC 5730 §3 result code.
type Code int

// Named result codes covered by the table.
const (
	CodeSuccess                    Code = 1000
	CodePendingAction              Code = 1001
	CodeNoMessages                 Code = 1300
	CodeAckToDequeue               Code = 1301
	CodeEndingSession              Code = 1500
	CodeUnknownCommand             Code = 2000
	CodeSyntaxError                Code = 2001
	CodeUseError                   Code = 2002
	CodeParamMissing               Code = 2003
	CodeParamRange                 Code = 2004
	CodeParamSyntax                Code = 2005
	CodeUnimplementedVersion       Code = 2100
	CodeUnimplementedCommand       Code = 2101
	CodeUnimplementedOption        Code = 2102
	CodeUnimplementedExtension     Code = 2103
	CodeBillingFailure             Code = 2104
	CodeNotEligibleForTransfer     Code = 2106
	CodeAuthenticationError        Code = 2200
	CodeAuthorizationError         Code = 2201
	CodeInvalidAuthInfo            Code = 2202
	CodePendingTransfer            Code = 2300
	CodeNotPendingTransfer         Code = 2301
	CodeObjectExists               Code = 2302
	CodeObjectDoesNotExist         Code = 2303
	CodeStatusProhibits            Code = 2304
	CodeAssociationProhibits       Code = 2305
	CodePolicyError                Code = 2306
	CodeUnimplementedObjectService Code = 2307
	CodeCommandFailed              Code = 2400
)

// Entry is one row of the result-code table.
type Entry struct {
	Code Code
	Msg  string
	RFC  string
}

var table = []Entry{
	{Code: CodeSuccess, Msg: "Command completed successfully", RFC: "RFC 5730 §3"},
	{Code: CodePendingAction, Msg: "Command completed successfully; action pending", RFC: "RFC 5730 §3"},
	{Code: CodeNoMessages, Msg: "Command completed successfully; no messages", RFC: "RFC 5730 §3; §2.9.2.3"},
	{Code: CodeAckToDequeue, Msg: "Command completed successfully; ack to dequeue", RFC: "RFC 5730 §3; §2.9.2.3"},
	{Code: CodeEndingSession, Msg: "Command completed successfully; ending session", RFC: "RFC 5730 §3; §2.9.1.2"},
	{Code: CodeUnknownCommand, Msg: "Unknown command", RFC: "RFC 5730 §3"},
	{Code: CodeSyntaxError, Msg: "Command syntax error", RFC: "RFC 5730 §3"},
	{Code: CodeUseError, Msg: "Command use error", RFC: "RFC 5730 §3; §2.9.1.1 (login inside a session: RFC-derived, interpreted)"},
	{Code: CodeParamMissing, Msg: "Required parameter missing", RFC: "RFC 5730 §3"},
	{Code: CodeParamRange, Msg: "Parameter value range error", RFC: "RFC 5730 §3"},
	{Code: CodeParamSyntax, Msg: "Parameter value syntax error", RFC: "RFC 5730 §3"},
	{Code: CodeUnimplementedVersion, Msg: "Unimplemented protocol version", RFC: "RFC 5730 §3; §2.9.1.1"},
	{Code: CodeUnimplementedCommand, Msg: "Unimplemented command", RFC: "RFC 5730 §3"},
	{Code: CodeUnimplementedOption, Msg: "Unimplemented option", RFC: "RFC 5730 §3; §2.9.1.1 (unsupported lang: RFC-derived, interpreted)"},
	{Code: CodeUnimplementedExtension, Msg: "Unimplemented extension", RFC: "RFC 5730 §3"},
	{Code: CodeBillingFailure, Msg: "Billing failure", RFC: "RFC 5730 §3"},
	{Code: CodeNotEligibleForTransfer, Msg: "Object is not eligible for transfer", RFC: "RFC 5730 §3"},
	{Code: CodeAuthenticationError, Msg: "Authentication error", RFC: "RFC 5730 §3; §2.9.1.1"},
	{Code: CodeAuthorizationError, Msg: "Authorization error", RFC: "RFC 5730 §3"},
	{Code: CodeInvalidAuthInfo, Msg: "Invalid authorization information", RFC: "RFC 5730 §3"},
	{Code: CodePendingTransfer, Msg: "Object pending transfer", RFC: "RFC 5730 §3"},
	{Code: CodeNotPendingTransfer, Msg: "Object not pending transfer", RFC: "RFC 5730 §3"},
	{Code: CodeObjectExists, Msg: "Object exists", RFC: "RFC 5730 §3"},
	{Code: CodeObjectDoesNotExist, Msg: "Object does not exist", RFC: "RFC 5730 §3"},
	{Code: CodeStatusProhibits, Msg: "Object status prohibits operation", RFC: "RFC 5730 §3"},
	{Code: CodeAssociationProhibits, Msg: "Object association prohibits operation", RFC: "RFC 5730 §3"},
	{Code: CodePolicyError, Msg: "Parameter value policy error", RFC: "RFC 5730 §3"},
	{Code: CodeUnimplementedObjectService, Msg: "Unimplemented object service", RFC: "RFC 5730 §3; §2.9.1.1 (undeclared or unoffered service: RFC-derived, interpreted)"},
	{Code: CodeCommandFailed, Msg: "Command failed", RFC: "RFC 5730 §3"},
}

var byCode = func() map[Code]Entry {
	m := make(map[Code]Entry, len(table))
	for _, e := range table {
		m[e.Code] = e
	}
	return m
}()

// Table returns a copy of the table, ascending by Code.
func Table() []Entry {
	out := make([]Entry, len(table))
	copy(out, table)
	return out
}

// Lookup returns the entry for c, or false when c is not in the table.
func Lookup(c Code) (Entry, bool) {
	e, ok := byCode[c]
	return e, ok
}

// MarkdownTable renders the table as a Markdown table for docs/result-codes.md.
func MarkdownTable() string {
	var b strings.Builder
	b.WriteString("| Code | Message | RFC reference |\n|---|---|---|\n")
	for _, e := range table {
		b.WriteString("| " + strconv.Itoa(int(e.Code)) + " | " + e.Msg + " | " + e.RFC + " |\n")
	}
	return b.String()
}
