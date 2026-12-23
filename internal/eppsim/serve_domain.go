package eppsim

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func (s *Server) domainCreate(sess *session, res command.Result, frame []byte) result.Spec {
	var p command.DomainCreate
	if err := command.DecodeObject(frame, "create", command.NSDomain, &p); err != nil {
		return decodeErrSpec("domain:create", err)
	}
	in := store.DomainCreate{Name: p.Name, Contacts: contactsIn(p.Contact)}
	if p.Period != nil {
		in.Period = p.Period.Value
		in.PeriodUnit = p.Period.Unit
	}
	if pw := domainPW(p.AuthInfo); pw != nil {
		in.AuthInfo = *pw
	}
	if p.Registrant != nil {
		in.Registrant = *p.Registrant
	}
	in.NS, in.HostAttr = nsIn(p.NS)
	in.NSAttr = nsAttrIn(p.NS)
	sd, spec, ok := secDNSCreateIn(frame)
	if !ok {
		return spec
	}
	if sd != nil {
		if len(sd.DSData) == 0 && len(sd.KeyData) == 0 {
			// RFC 5910 dsOrKeyType requires dsData+ or keyData+.
			return result.Spec{Code: result.CodeParamMissing, Value: "secDNS:dsData", Reason: "secDNS:create needs at least one dsData"}
		}
		in.DS = dsIn(sd.DSData)
		in.MaxSigLife = sd.MaxSigLife
		in.KeyData = sd.HasKeyData()
	}
	in.TRID = s.pendingTRIDFor(sess, res, store.PendingCreate)
	sv := in.TRID.Sv
	v, err := sess.reg.CreateDomain(sess.clID, in)
	if err != nil {
		spec := storeErrSpec(err)
		spec.SvTRID = sv
		return spec
	}
	code := result.CodeSuccess
	if v.Pending {
		code = result.CodePendingAction
	}
	return result.Spec{Code: code, ResData: domainCreData(v), SvTRID: sv}
}

// dsIn converts decoded dsData to store input.
func dsIn(ds []command.SecDNSDSData) []store.DSInput {
	out := make([]store.DSInput, 0, len(ds))
	for _, d := range ds {
		out = append(out, store.DSInput{KeyTag: d.KeyTag, Alg: d.Alg, DigestType: d.DigestType, Digest: d.Digest})
	}
	return out
}

// secDNSCreateIn decodes the optional secDNS:create extension. ok=false with a Spec means a decode error.
func secDNSCreateIn(frame []byte) (p *command.SecDNSCreate, spec result.Spec, ok bool) {
	var c command.SecDNSCreate
	err := command.DecodeExtension(frame, "create", command.NSSecDNS, &c)
	if errors.Is(err, command.ErrNoPayload) {
		return nil, result.Spec{}, true
	}
	if err != nil {
		return nil, decodeErrSpec("secDNS:create", err), false
	}
	return &c, result.Spec{}, true
}

// secDNSUpdateIn applies an optional secDNS:update extension to in.
func secDNSUpdateIn(frame []byte, in *store.DomainUpdate) (result.Spec, bool) {
	var u command.SecDNSUpdate
	err := command.DecodeExtension(frame, "update", command.NSSecDNS, &u)
	if errors.Is(err, command.ErrNoPayload) {
		return result.Spec{}, true
	}
	if err != nil {
		return decodeErrSpec("secDNS:update", err), false
	}
	switch u.Urgent {
	case "true", "1":
		in.Urgent = true
	case "", "false", "0":
	default:
		return result.Spec{Code: result.CodeParamSyntax, Value: "secDNS:update", Reason: "urgent must be a boolean"}, false
	}
	in.KeyData = u.HasKeyData()
	ch := store.DSChange{}
	if u.Rem != nil {
		if u.Rem.All != nil && len(u.Rem.DSData) > 0 {
			return result.Spec{Code: result.CodeParamSyntax, Value: "secDNS:rem", Reason: "rem takes either all or dsData"}, false
		}
		if u.Rem.All != nil {
			switch strings.TrimSpace(*u.Rem.All) {
			case "true", "1":
				ch.RemAll = true
			case "false", "0":
			default:
				return result.Spec{Code: result.CodeParamSyntax, Value: "secDNS:all", Reason: "all must be a boolean"}, false
			}
		}
		ch.Rem = dsIn(u.Rem.DSData)
	}
	if u.Add != nil {
		if len(u.Add.DSData)+len(u.Add.KeyData) == 0 {
			return result.Spec{Code: result.CodeParamMissing, Value: "secDNS:add", Reason: "add needs at least one dsData"}, false
		}
		ch.Add = dsIn(u.Add.DSData)
	}
	if u.Chg != nil {
		ch.MaxSigLife = u.Chg.MaxSigLife
	}
	in.SecDNS = &ch
	return result.Spec{}, true
}

// secDNSInfData renders RFC 5910 §4.1 infData: maxSigLife? then dsData+.
func secDNSInfData(v store.DomainView) string {
	if len(v.DS) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<secDNS:infData xmlns:secDNS="` + command.NSSecDNS + `">`)
	if v.MaxSigLife > 0 {
		b.WriteString(`<secDNS:maxSigLife>` + strconv.Itoa(v.MaxSigLife) + `</secDNS:maxSigLife>`)
	}
	for _, d := range v.DS {
		b.WriteString(`<secDNS:dsData><secDNS:keyTag>` + strconv.Itoa(d.KeyTag) + `</secDNS:keyTag><secDNS:alg>` + strconv.Itoa(d.Alg) +
			`</secDNS:alg><secDNS:digestType>` + strconv.Itoa(d.DigestType) + `</secDNS:digestType><secDNS:digest>` + esc(d.Digest) +
			`</secDNS:digest></secDNS:dsData>`)
	}
	b.WriteString(`</secDNS:infData>`)
	return b.String()
}

// domainInfoExt renders the domain:info response extensions (D-21). Under --strict-services an extension is
// included only if the client declared its URI at login (RFC 5730 §2.9.3.1); otherwise always when applicable.
func (s *Server) domainInfoExt(sess *session, v store.DomainView) string {
	var b strings.Builder
	if !s.cfg.StrictServices || sess.hasExtURI(command.NSSecDNS) {
		b.WriteString(secDNSInfData(v))
	}
	if len(v.RGPStatuses) > 0 && (!s.cfg.StrictServices || sess.hasExtURI(command.NSRGP)) {
		b.WriteString(rgpInfData(v.RGPStatuses))
	}
	return b.String()
}

// rgpInfData renders the RFC 3915 info extension.
func rgpInfData(statuses []string) string {
	var b strings.Builder
	b.WriteString(`<rgp:infData xmlns:rgp="` + command.NSRGP + `">`)
	for _, s := range statuses {
		b.WriteString(`<rgp:rgpStatus s="` + esc(s) + `"/>`)
	}
	b.WriteString(`</rgp:infData>`)
	return b.String()
}

// rgpUpData renders the RFC 3915 restore-request response extension.
func rgpUpData(status string) string {
	return `<rgp:upData xmlns:rgp="` + command.NSRGP + `"><rgp:rgpStatus s="` + esc(status) + `"/></rgp:upData>`
}

// nsIn extracts hostObj names and whether any hostAttr was sent; nil-safe.
func nsIn(ns *command.DomainNS) (names []string, hostAttr bool) {
	if ns == nil {
		return nil, false
	}
	return ns.HostObj, len(ns.HostAttr) > 0
}

// nsAttrIn maps hostAttr elements to store input; nil-safe.
func nsAttrIn(ns *command.DomainNS) []store.HostAttrInput {
	if ns == nil {
		return nil
	}
	out := make([]store.HostAttrInput, 0, len(ns.HostAttr))
	for _, a := range ns.HostAttr {
		in := store.HostAttrInput{Name: a.HostName}
		for _, ad := range a.HostAddr {
			in.Addrs = append(in.Addrs, store.HostAddrInput{IP: ad.IP, Value: ad.Value})
		}
		out = append(out, in)
	}
	return out
}

func contactsIn(cs []command.DomainContactRef) []store.DomainContact {
	out := make([]store.DomainContact, 0, len(cs))
	for _, c := range cs {
		out = append(out, store.DomainContact{Type: c.Type, ID: c.ID})
	}
	return out
}

func domainPW(a *command.DomainAuthInfo) *string {
	if a == nil {
		return nil
	}
	return a.PW
}

func domainCreData(d store.DomainView) string {
	return `<domain:creData xmlns:domain="` + command.NSDomain + `">` +
		`<domain:name>` + esc(d.Name) + `</domain:name>` +
		`<domain:crDate>` + fmtDate(d.CrDate) + `</domain:crDate>` +
		`<domain:exDate>` + fmtDate(d.ExDate) + `</domain:exDate>` +
		`</domain:creData>`
}

func (s *Server) domainInfo(sess *session, frame []byte) result.Spec {
	var p command.DomainInfo
	if err := command.DecodeObject(frame, "info", command.NSDomain, &p); err != nil {
		return decodeErrSpec("domain:info", err)
	}
	v, withAuth, err := sess.reg.InfoDomain(sess.clID, p.Name.Value, domainPW(p.AuthInfo), p.Name.Hosts)
	if err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess, ResData: domainInfData(v, withAuth), Ext: s.domainInfoExt(sess, v) + s.prof.DomainInfoExt(s.profileEnv(sess), v)}
}

func (s *Server) domainUpdate(sess *session, res command.Result, frame []byte) result.Spec {
	var p command.DomainUpdate
	if err := command.DecodeObject(frame, "update", command.NSDomain, &p); err != nil {
		return decodeErrSpec("domain:update", err)
	}
	in := store.DomainUpdate{Name: p.Name}
	if p.Add != nil {
		var ha bool
		in.AddNS, ha = nsIn(p.Add.NS)
		in.HostAttr = in.HostAttr || ha
		in.AddAttr = nsAttrIn(p.Add.NS)
		in.AddContacts = contactsIn(p.Add.Contact)
		in.AddStatus = statusList(p.Add.Status)
	}
	if p.Rem != nil {
		var ha bool
		in.RemNS, ha = nsIn(p.Rem.NS)
		in.HostAttr = in.HostAttr || ha
		for _, a := range nsAttrIn(p.Rem.NS) {
			in.RemAttr = append(in.RemAttr, a.Name)
		}
		in.RemContacts = contactsIn(p.Rem.Contact)
		in.RemStatus = statusList(p.Rem.Status)
	}
	if p.Chg != nil {
		in.Registrant = p.Chg.Registrant
		if p.Chg.AuthInfo != nil {
			pw := ""
			if p.Chg.AuthInfo.PW != nil {
				pw = *p.Chg.AuthInfo.PW
			}
			in.AuthInfo = &pw
		}
	}
	var rp command.RGPUpdate
	if err := command.DecodeExtension(frame, "update", command.NSRGP, &rp); err == nil {
		return s.domainRestore(sess, frame, p, &rp)
	} else if !errors.Is(err, command.ErrNoPayload) {
		return decodeErrSpec("rgp:update", err)
	}
	if spec, ok := secDNSUpdateIn(frame, &in); !ok {
		return spec
	}
	in.TRID = s.pendingTRIDFor(sess, res, store.PendingUpdate)
	sv := in.TRID.Sv
	v, err := sess.reg.UpdateDomain(sess.clID, in)
	if err != nil {
		spec := storeErrSpec(err)
		spec.SvTRID = sv
		return spec
	}
	if v.Pending {
		return result.Spec{Code: result.CodePendingAction, SvTRID: sv}
	}
	return result.Spec{Code: result.CodeSuccess, SvTRID: sv}
}

func (s *Server) domainRenew(sess *session, res command.Result, frame []byte) result.Spec {
	var p command.DomainRenew
	if err := command.DecodeObject(frame, "renew", command.NSDomain, &p); err != nil {
		return decodeErrSpec("domain:renew", err)
	}
	in := store.DomainRenew{Name: p.Name, CurExpDate: p.CurExpDate}
	if p.Period != nil {
		in.Period = p.Period.Value
		in.PeriodUnit = p.Period.Unit
	}
	in.TRID = s.pendingTRIDFor(sess, res, store.PendingRenew)
	sv := in.TRID.Sv
	v, err := sess.reg.RenewDomain(sess.clID, in)
	if err != nil {
		spec := storeErrSpec(err)
		spec.SvTRID = sv
		return spec
	}
	if v.Pending {
		return result.Spec{Code: result.CodePendingAction, SvTRID: sv}
	}
	return result.Spec{Code: result.CodeSuccess, ResData: domainRenData(v), SvTRID: sv}
}

func (s *Server) domainDelete(sess *session, frame []byte) result.Spec {
	var p command.DomainDelete
	if err := command.DecodeObject(frame, "delete", command.NSDomain, &p); err != nil {
		return decodeErrSpec("domain:delete", err)
	}
	opts, spec := s.prof.PreDomainDelete(s.profileEnv(sess), frame)
	if spec != nil {
		return *spec
	}
	pending, err := sess.reg.DeleteDomainOpts(sess.clID, p.Name, opts)
	if err != nil {
		return storeErrSpec(err)
	}
	if pending {
		return result.Spec{Code: result.CodePendingAction}
	}
	return result.Spec{Code: result.CodeSuccess}
}

// domainInfData renders RFC 5731 section 3.1.2 element order.
func domainInfData(v store.DomainView, withAuth bool) string {
	var b strings.Builder
	b.WriteString(`<domain:infData xmlns:domain="` + command.NSDomain + `">`)
	b.WriteString(`<domain:name>` + esc(v.Name) + `</domain:name>`)
	b.WriteString(`<domain:roid>` + esc(v.ROID) + `</domain:roid>`)
	for _, st := range v.Statuses {
		b.WriteString(`<domain:status s="` + esc(st) + `"/>`)
	}
	if v.Registrant != "" {
		b.WriteString(`<domain:registrant>` + esc(v.Registrant) + `</domain:registrant>`)
	}
	for _, c := range v.Contacts {
		b.WriteString(`<domain:contact type="` + esc(c.Type) + `">` + esc(c.ID) + `</domain:contact>`)
	}
	if len(v.NSAttr) > 0 {
		b.WriteString(`<domain:ns>`)
		for _, a := range v.NSAttr {
			b.WriteString(`<domain:hostAttr><domain:hostName>` + esc(a.Name) + `</domain:hostName>`)
			for _, ad := range a.Addrs {
				b.WriteString(`<domain:hostAddr ip="` + esc(ad.IP) + `">` + esc(ad.Value) + `</domain:hostAddr>`)
			}
			b.WriteString(`</domain:hostAttr>`)
		}
		b.WriteString(`</domain:ns>`)
	}
	if len(v.NS) > 0 {
		b.WriteString(`<domain:ns>`)
		for _, n := range v.NS {
			b.WriteString(`<domain:hostObj>` + esc(n) + `</domain:hostObj>`)
		}
		b.WriteString(`</domain:ns>`)
	}
	for _, h := range v.Hosts {
		b.WriteString(`<domain:host>` + esc(h) + `</domain:host>`)
	}
	b.WriteString(`<domain:clID>` + esc(v.ClID) + `</domain:clID>`)
	b.WriteString(`<domain:crID>` + esc(v.CrID) + `</domain:crID>`)
	b.WriteString(`<domain:crDate>` + fmtDate(v.CrDate) + `</domain:crDate>`)
	if !v.UpDate.IsZero() {
		if v.UpID != "" { // upID has a 3-character minimum; system updates (clock-driven) have no updater
			b.WriteString(`<domain:upID>` + esc(v.UpID) + `</domain:upID>`)
		}
		b.WriteString(`<domain:upDate>` + fmtDate(v.UpDate) + `</domain:upDate>`)
	}
	b.WriteString(`<domain:exDate>` + fmtDate(v.ExDate) + `</domain:exDate>`)
	if !v.TrDate.IsZero() {
		b.WriteString(`<domain:trDate>` + fmtDate(v.TrDate) + `</domain:trDate>`)
	}
	if withAuth {
		b.WriteString(`<domain:authInfo><domain:pw>` + esc(v.AuthInfo) + `</domain:pw></domain:authInfo>`)
	}
	b.WriteString(`</domain:infData>`)
	return b.String()
}

func domainRenData(v store.DomainView) string {
	return `<domain:renData xmlns:domain="` + command.NSDomain + `">` +
		`<domain:name>` + esc(v.Name) + `</domain:name>` +
		`<domain:exDate>` + fmtDate(v.ExDate) + `</domain:exDate>` +
		`</domain:renData>`
}

// domainTransfer runs one domain:transfer op (RFC 5731 §3.1.3 query, §3.2.4 transform). Every success carries
// trnData; request answers 1001 while pending (D-06), 1000 when a profile completes it at once (nicat, D-14); the others 1000.
func (s *Server) domainTransfer(sess *session, res command.Result, frame []byte) result.Spec {
	switch res.TransferOp {
	case "request", "approve", "reject", "cancel", "query":
	case "":
		return result.Spec{Code: result.CodeSyntaxError, Value: "op", Reason: "transfer needs an op attribute: request, approve, reject, cancel or query"}
	default:
		return result.Spec{Code: result.CodeSyntaxError, Value: res.TransferOp, Reason: "transfer op must be request, approve, reject, cancel or query"}
	}
	var p command.DomainTransfer
	if err := command.DecodeObject(frame, "transfer", command.NSDomain, &p); err != nil {
		return decodeErrSpec("domain:transfer", err)
	}
	pre, rej := s.prof.PreDomainTransfer(s.profileEnv(sess), res.TransferOp, frame)
	if rej != nil {
		return *rej
	}
	var v store.TransferView
	var err error
	code := result.CodeSuccess
	var sv string // svTRID shared by the response and a transfer request's pending action (31-09)
	switch res.TransferOp {
	case "request":
		in := store.DomainTransferReq{Name: p.Name, AuthInfo: domainPW(p.AuthInfo)}
		if p.Period != nil {
			in.Period, in.PeriodUnit = p.Period.Value, p.Period.Unit
		}
		sv = s.nextSvTRID()
		in.TRID = store.TRID{Cl: res.ClTRID, Sv: sv}
		in.Ext = pre.Ext
		v, err = sess.reg.TransferRequest(sess.clID, in)
	case "approve":
		v, err = sess.reg.TransferApprove(sess.clID, p.Name)
	case "reject":
		v, err = sess.reg.TransferRejectReason(sess.clID, p.Name, pre.NackReason)
	case "cancel":
		v, err = sess.reg.TransferCancel(sess.clID, p.Name)
	case "query":
		v, err = sess.reg.TransferQuery(sess.clID, p.Name)
	}
	if err != nil {
		spec := storeErrSpec(err)
		spec.SvTRID = sv
		return spec
	}
	if res.TransferOp == "request" && v.Status == store.TrPending {
		code = result.CodePendingAction
	}
	return result.Spec{Code: code, ResData: domainTrnData(v), SvTRID: sv}
}

// domainRestore handles the RFC 3915 two-step restore (rgp:update with rgp:restore op=request|report).
func (s *Server) domainRestore(sess *session, frame []byte, p command.DomainUpdate, rp *command.RGPUpdate) result.Spec {
	if !sess.reg.RGPEnabled() {
		return result.Spec{Code: result.CodeUnimplementedOption, Value: "rgp:restore", Reason: "RGP is not enabled on this server (--rgp)"}
	}
	var sd command.SecDNSUpdate
	secErr := command.DecodeExtension(frame, "update", command.NSSecDNS, &sd)
	if p.Add != nil || p.Rem != nil || (p.Chg != nil && (p.Chg.Registrant != nil || p.Chg.AuthInfo != nil)) || secErr == nil {
		return result.Spec{Code: result.CodePolicyError, Value: "rgp:restore", Reason: "a restore update must not change anything else"}
	}
	r := rp.Restore
	if r == nil {
		return result.Spec{Code: result.CodeParamMissing, Value: "rgp:restore", Reason: "rgp:update needs a restore element"}
	}
	switch r.Op {
	case "":
		return result.Spec{Code: result.CodeParamMissing, Value: "op", Reason: `restore needs op="request" or op="report"`}
	case "request":
		if r.Report != nil {
			return result.Spec{Code: result.CodeParamSyntax, Value: "rgp:restore", Reason: "op=request must not carry a report"}
		}
		if _, err := sess.reg.RestoreRequest(sess.clID, p.Name); err != nil {
			return storeErrSpec(err)
		}
		if sess.reg.RestoreMode() == store.RestoreModeRequest {
			// The domain is already active, so there is no pendingRestore to report in rgp:upData.
			return result.Spec{Code: result.CodeSuccess}
		}
		return result.Spec{Code: result.CodeSuccess, Ext: rgpUpData(store.RGPPendingRestore)}
	case "report":
		if r.Report == nil {
			return result.Spec{Code: result.CodeParamMissing, Value: "rgp:report", Reason: "op=report needs a report"}
		}
		if spec := validateRestoreReport(r.Report); spec.Code != 0 {
			return spec
		}
		if _, err := sess.reg.RestoreReport(sess.clID, p.Name); err != nil {
			return storeErrSpec(err)
		}
		return result.Spec{Code: result.CodeSuccess}
	default:
		return result.Spec{Code: result.CodeParamSyntax, Value: r.Op, Reason: `op must be "request" or "report"`}
	}
}

// validateRestoreReport checks the schema-required report fields (D-08); zero Code means valid.
func validateRestoreReport(r *command.RGPReport) result.Spec {
	for _, m := range []struct {
		v    *command.RGPMixed
		name string
	}{{r.PreData, "rgp:preData"}, {r.PostData, "rgp:postData"}} {
		if m.v == nil || m.v.Inner == "" {
			return result.Spec{Code: result.CodeParamMissing, Value: m.name, Reason: m.name + " is required in a restore report"}
		}
	}
	for _, t := range []struct {
		v    *string
		name string
	}{{r.DelTime, "rgp:delTime"}, {r.ResTime, "rgp:resTime"}} {
		if t.v == nil || *t.v == "" {
			return result.Spec{Code: result.CodeParamMissing, Value: t.name, Reason: t.name + " is required in a restore report"}
		}
		if _, err := time.Parse(time.RFC3339, *t.v); err != nil {
			return result.Spec{Code: result.CodeParamSyntax, Value: t.name, Reason: "must be an RFC 3339 date-time such as 2026-01-15T10:00:00Z"}
		}
	}
	if r.ResReason == nil || *r.ResReason == "" {
		return result.Spec{Code: result.CodeParamMissing, Value: "rgp:resReason", Reason: "rgp:resReason is required in a restore report"}
	}
	n := 0
	for _, st := range r.Statement {
		if st.Text != "" {
			n++
		}
	}
	if n < 2 {
		return result.Spec{Code: result.CodeParamMissing, Value: "rgp:statement", Reason: "a report needs both statements"}
	}
	if n > 2 {
		return result.Spec{Code: result.CodeParamSyntax, Value: "rgp:statement", Reason: "at most two statements"}
	}
	return result.Spec{}
}

// pendingTRIDFor allocates the svTRID of a command whose op is a pending action (31-10) and returns the
// store TRID (the client's clTRID plus that svTRID). It allocates only when the op is enabled, so the mock-N
// sequence is unchanged otherwise (zero TRID); the caller reuses TRID.Sv in the response (also on errors).
func (s *Server) pendingTRIDFor(sess *session, res command.Result, op store.PendingOps) store.TRID {
	if !sess.reg.PendingEnabled(op) {
		return store.TRID{}
	}
	return store.TRID{Cl: res.ClTRID, Sv: s.nextSvTRID()}
}
