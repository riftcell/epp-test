package store

import (
	"slices"
	"sort"
)

// ContactClientStatuses lists the statuses a client may set on a contact.
var ContactClientStatuses = []string{"clientDeleteProhibited", "clientTransferProhibited", "clientUpdateProhibited"}

// HostClientStatuses lists the statuses a client may set on a host.
var HostClientStatuses = []string{"clientDeleteProhibited", "clientUpdateProhibited"}

var knownStatuses = []string{
	"ok", "linked", "inactive", "pendingCreate", "pendingDelete", "pendingRenew", "pendingTransfer", "pendingUpdate",
	"clientDeleteProhibited", "clientHold", "clientRenewProhibited", "clientTransferProhibited", "clientUpdateProhibited",
	"serverDeleteProhibited", "serverHold", "serverRenewProhibited", "serverTransferProhibited", "serverUpdateProhibited",
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// applyStatusChange validates every entry first and returns (cur - rem) + add, sorted and deduped.
func applyStatusChange(cur, add, rem, allowed []string) ([]string, error) {
	for _, s := range append(append([]string{}, add...), rem...) {
		if !contains(knownStatuses, s) {
			return nil, errf(KindSyntax, s, "unknown status value")
		}
		if !contains(allowed, s) {
			return nil, errf(KindPolicy, s, "status is not client-settable on this object")
		}
	}
	for _, s := range rem {
		if !contains(cur, s) {
			return nil, errf(KindPolicy, s, "status is not set")
		}
	}
	for _, s := range add {
		if contains(cur, s) && !contains(rem, s) {
			return nil, errf(KindPolicy, s, "status is already set")
		}
	}
	set := map[string]bool{}
	for _, s := range cur {
		if !contains(rem, s) {
			set[s] = true
		}
	}
	for _, s := range add {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

// DomainClientStatuses lists the statuses a client may set on a domain (D-19, D-20).
var DomainClientStatuses = []string{"clientDeleteProhibited", "clientHold", "clientRenewProhibited", "clientTransferProhibited", "clientUpdateProhibited"}

// ServerStatuses lists the statuses only the in-process API may set (D-18).
var ServerStatuses = []string{"serverDeleteProhibited", "serverHold", "serverRenewProhibited", "serverTransferProhibited", "serverUpdateProhibited"}

// Operations checked by checkProhibited.
const (
	OpUpdate   = "update"
	OpDelete   = "delete"
	OpRenew    = "renew"
	OpTransfer = "transfer" // domain transfer request, checked against transfer-prohibited statuses
)

// prohibitionFor returns the client and server status blocking op.
func prohibitionFor(op string) (client, server string) {
	switch op {
	case OpUpdate:
		return "clientUpdateProhibited", "serverUpdateProhibited"
	case OpDelete:
		return "clientDeleteProhibited", "serverDeleteProhibited"
	case OpRenew:
		return "clientRenewProhibited", "serverRenewProhibited"
	case OpTransfer:
		return "clientTransferProhibited", "serverTransferProhibited"
	}
	return "", ""
}

// checkProhibited returns KindProhibited (2304) when stored statuses block op. removing lists statuses the same
// update removes; only for OpUpdate does removing the client prohibition lift it (OBJ-05, D-19).
func checkProhibited(stored []string, op string, removing []string) error {
	if contains(stored, "pendingDelete") {
		return errf(KindProhibited, "pendingDelete", "object is pending delete")
	}
	for _, ps := range []string{"pendingCreate", "pendingRenew", "pendingUpdate"} {
		if contains(stored, ps) {
			return errf(KindProhibited, ps, "object has a pending action ("+ps+")")
		}
	}
	if op != OpTransfer && contains(stored, "pendingTransfer") {
		return errf(KindProhibited, "pendingTransfer", "object is pending transfer")
	}
	client, server := prohibitionFor(op)
	if server != "" && contains(stored, server) {
		return errf(KindProhibited, server, "operation prohibited by server status "+server)
	}
	if client != "" && contains(stored, client) && (op != OpUpdate || !contains(removing, client)) {
		return errf(KindProhibited, client, "operation prohibited by client status "+client+"; remove it first")
	}
	return nil
}

// DomainStatuses returns the rendered domain statuses: stored + derived inactive (no NS) or ok (nothing else), sorted (D-21).
func DomainStatuses(stored []string, nsCount int) []string {
	out := slices.Clone(stored)
	if nsCount == 0 {
		out = append(out, "inactive")
	}
	if len(out) == 0 {
		return []string{"ok"}
	}
	sort.Strings(out)
	return out
}

// ObjectStatuses returns rendered contact/host statuses: ok only when nothing is stored, plus derived linked.
func ObjectStatuses(stored []string, linked bool) []string {
	out := slices.Clone(stored)
	if linked {
		out = append(out, "linked")
	}
	sort.Strings(out)
	if len(stored) == 0 {
		out = append([]string{"ok"}, out...)
	}
	return out
}
