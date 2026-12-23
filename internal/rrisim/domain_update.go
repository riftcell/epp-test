package rrisim

import (
	"sort"
	"time"
)

// statusMessages renders the INFO/WARNING line that reports the predelegation
// outcome of a CREATE, UPDATE or CHHOLDER.
func statusMessages(status string, now time.Time) []Msg {
	if status == StatusFailed {
		return []Msg{CodePredelegationFailed.Msg(ts(now))}
	}
	return []Msg{CodeStatusConnect.Msg()}
}

// testInfo appends the test-platform INFO line when configured.
func (r *Registry) testInfo(resp *Response) {
	if r.cfg.TestPlatformInfo {
		resp.Messages = append(resp.Messages, CodeTestEnv.Msg())
	}
}

func sameSet(a, b []string) bool {
	x := append([]string(nil), a...)
	y := append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// DomainUpdate handles UPDATE for object domain. Holder-independent data is
// replaced wholesale: omitted generalrequest/abusecontact are removed.
func (r *Registry) DomainUpdate(q Request) Response {
	return withCTID(q, r.applyData(q, false))
}

// DomainChHolder handles CHHOLDER for object domain.
func (r *Registry) DomainChHolder(q Request) Response {
	return withCTID(q, r.applyData(q, true))
}

// applyData implements UPDATE and CHHOLDER.
//
// UPDATE conflict (handbook rejects, error table lists the warning): D-11
// locked, ledger row MEDIUM-LOW. Predelegation runs on every UPDATE; a
// failing result starts a new failed window, a passing one returns to connect.
func (r *Registry) applyData(q Request, chholder bool) Response {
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
	if d.Status == StatusRedemption {
		return Failure(CodeInRedemption, name)
	}
	if d.Sponsor != q.RegAcc {
		return Failure(CodeOtherProvider, name)
	}
	in := inputFrom(q, name, ace)
	if chholder {
		if f := r.validateData(q.RegAcc, in, name, true); f != nil {
			return *f
		}
	} else {
		if len(in.Holders) > 0 && !sameSet(in.Holders, d.Holders) {
			return Failure(CodeMockHolderMismatch)
		}
		merged := in
		merged.Holders = d.Holders
		if len(in.Holders) > 0 {
			merged.Holders = in.Holders
		}
		if f := r.validateData(q.RegAcc, merged, name, false); f != nil {
			return *f
		}
	}
	status, deadline := r.statusFor(name, in.Nservers, now)
	d.Status = status
	d.FailedDeadline = deadline
	d.Nservers = in.Nservers
	d.Dnskeys = in.dnskeys()
	d.GeneralRequest, d.AbuseContact = "", ""
	if len(in.GeneralRequest) > 0 {
		d.GeneralRequest = in.GeneralRequest[0]
	}
	if len(in.AbuseContact) > 0 {
		d.AbuseContact = in.AbuseContact[0]
	}
	d.Changed = now
	resp := Response{Result: "success"}
	if chholder {
		d.Holders = in.Holders
		if d.AuthInfo1 != nil || d.AuthInfo2 != nil {
			resp.Messages = append(resp.Messages, CodeAuthInfoRemoved.Msg())
		}
		d.AuthInfo1, d.AuthInfo2 = nil, nil
	}
	resp.Messages = append(resp.Messages, statusMessages(status, now)...)
	resp.Messages = append(resp.Messages, dnskeyMsgs(d.Dnskeys)...)
	r.testInfo(&resp)
	return resp
}
