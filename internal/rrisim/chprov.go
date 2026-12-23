package rrisim

// DomainChProv handles CHPROV: a RegAcc takes over a domain by presenting a
// valid AuthInfo1 or AuthInfo2. The request data replaces the stored data and
// the AuthInfo is consumed. Strict readings (assumption, unverified): any
// holder change clears all AuthInfo, redemptionPeriod accepts AuthInfo2 only.
func (r *Registry) DomainChProv(q Request) Response {
	return withCTID(q, r.domainChProv(q))
}

func (r *Registry) domainChProv(q Request) Response {
	name, ace, f := parseDomainName(q)
	if f != nil {
		return *f
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return Failure(CodeDomainNotExist)
	}
	if d.Sponsor == q.RegAcc {
		return Failure(CodeOwnDomain)
	}
	plains := q.all("authinfo")
	if len(plains) == 0 {
		return Failure(CodeAuthInfoMissing)
	}
	kind, matched := matchAuthInfo(d, plains[0], now)
	if !matched || (kind == 1 && (d.Status == StatusRedemption || d.Transit)) {
		return Failure(CodeAuthInfoMismatch)
	}
	in := inputFrom(q, name, ace)
	if len(in.Holders) == 0 {
		return Failure(CodeChprovDataMissing)
	}
	if f := r.validateData(q.RegAcc, in, name, true); f != nil {
		return *f
	}
	status, deadline := r.statusFor(name, in.Nservers, now)

	// Everything validated: mutate in one block.
	oldSponsor := d.Sponsor
	holderChanged := !sameSet(in.Holders, d.Holders)
	hadAuthInfo := d.AuthInfo1 != nil || d.AuthInfo2 != nil
	d.Sponsor = q.RegAcc
	d.Holders = in.Holders
	d.Nservers = in.Nservers
	d.Dnskeys = in.dnskeys()
	d.GeneralRequest, d.AbuseContact = "", ""
	if len(in.GeneralRequest) > 0 {
		d.GeneralRequest = in.GeneralRequest[0]
	}
	if len(in.AbuseContact) > 0 {
		d.AbuseContact = in.AbuseContact[0]
	}
	d.Status = status
	d.FailedDeadline = deadline
	d.WasFailed = status == StatusFailed
	d.RedemptionEnd = zeroTime
	d.DeletedBy = ""
	switch {
	case holderChanged || kind == 2:
		d.AuthInfo1, d.AuthInfo2 = nil, nil
	default:
		d.AuthInfo1 = nil
	}
	d.Transit = false
	d.Changed = now
	if oldSponsor != "" && oldSponsor != DenicSponsor {
		r.enqueueLocked(oldSponsor, "chprovauthinfo", now, d.Name, d.ACE,
			KV{"Chprov-to", q.RegAcc}, KV{"Chprov-from", oldSponsor})
	}
	resp := Response{Result: "success"}
	if holderChanged && hadAuthInfo {
		resp.Messages = append(resp.Messages, CodeAuthInfoRemoved.Msg())
	}
	resp.Messages = append(resp.Messages, statusMessages(status, now)...)
	resp.Messages = append(resp.Messages, dnskeyMsgs(d.Dnskeys)...)
	r.testInfo(&resp)
	return resp
}
