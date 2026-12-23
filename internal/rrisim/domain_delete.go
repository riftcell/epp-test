package rrisim

// DomainDelete handles DELETE for object domain: the domain enters the
// redemption period and can be restored by the deleting RegAcc.
func (r *Registry) DomainDelete(q Request) Response {
	name, _, f := parseDomainName(q)
	if f != nil {
		return withCTID(q, *f)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return withCTID(q, Failure(CodeDomainNotExist))
	}
	if d.Status == StatusRedemption {
		return withCTID(q, Failure(CodeInRedemption, name))
	}
	if d.Sponsor != q.RegAcc {
		return withCTID(q, Failure(CodeOtherProvider, name))
	}
	if h := nonEmpty(q.all("holder")); len(h) > 0 && !sameSet(h, d.Holders) {
		return withCTID(q, Failure(CodeMockHolderMismatch))
	}
	d.WasFailed = d.Status == StatusFailed
	d.Status = StatusRedemption
	d.DeletedBy = q.RegAcc
	d.RedemptionEnd = now.Add(r.cfg.Redemption)
	d.FailedDeadline = zeroTime
	d.AuthInfo1, d.AuthInfo2 = nil, nil
	d.Changed = now
	resp := Response{Result: "success"}
	r.testInfo(&resp)
	return withCTID(q, resp)
}

// DomainRestore handles RESTORE: only the deleting RegAcc may restore.
func (r *Registry) DomainRestore(q Request) Response {
	name, _, f := parseDomainName(q)
	if f != nil {
		return withCTID(q, *f)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return withCTID(q, Failure(CodeDomainNotExist))
	}
	if d.Status != StatusRedemption {
		return withCTID(q, Failure(CodeNotInRGP))
	}
	if d.DeletedBy != q.RegAcc {
		return withCTID(q, Failure(CodeOtherProvider, name))
	}
	if d.WasFailed {
		d.Status = StatusFailed
		d.FailedDeadline = now.Add(r.cfg.FailedWindow)
	} else {
		d.Status = StatusConnect
		d.FailedDeadline = zeroTime
	}
	d.RedemptionEnd = zeroTime
	d.DeletedBy = ""
	d.WasFailed = false
	d.Changed = now
	resp := Response{Result: "success"}
	r.testInfo(&resp)
	return withCTID(q, resp)
}
