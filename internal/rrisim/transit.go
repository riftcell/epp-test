package rrisim

import "strings"

// transitDisconnectNS replaces the nameservers on TRANSIT with disconnect=true
// (mock constant, LOW confidence).
const transitDisconnectNS = "ns.transit.denic.invalid"

// DomainTransit handles TRANSIT: the sponsor hands the domain to DENIC
// administration. AuthInfo1 is removed, AuthInfo2 survives, so a later
// AUTHINFO2 + CHPROV by another RegAcc can take the domain over. Holders and
// connect status are kept (assumption, unverified); no queue message.
func (r *Registry) DomainTransit(q Request) Response {
	return withCTID(q, r.domainTransit(q))
}

func (r *Registry) domainTransit(q Request) Response {
	name, _, f := parseDomainName(q)
	if f != nil {
		return *f
	}
	disconnect := false
	if v := q.first("disconnect"); v != "" {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true":
			disconnect = true
		case "false":
		default:
			return Failure(CodeRecursiveBad)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return Failure(CodeDomainNotExist)
	}
	if d.Sponsor != q.RegAcc {
		return Failure(CodeOtherProvider, name)
	}
	if d.Transit {
		return Failure(CodeMockTransitAlready)
	}
	if d.Status == StatusRedemption {
		return Failure(CodeInRedemption, name)
	}
	if d.Status == StatusFailed {
		return Failure(CodeMockTransitFailed)
	}
	resp := Response{Result: "success"}
	if d.AuthInfo1 != nil {
		resp.Messages = append(resp.Messages, CodeAuthInfoRemoved.Msg())
	}
	d.Sponsor = DenicSponsor
	d.Transit = true
	d.AuthInfo1 = nil
	d.GeneralRequest, d.AbuseContact = "", ""
	if disconnect {
		d.Nservers = []Nserver{{Host: transitDisconnectNS}}
	}
	d.Changed = now
	resp.Messages = append(resp.Messages, statusMessages(d.Status, now)...)
	r.testInfo(&resp)
	return resp
}
