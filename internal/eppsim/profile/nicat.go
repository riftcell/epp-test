package profile

import (
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// nicat rule ids; each has an entry in data/nicat/ledger.yaml.
const (
	RuleNicatVerificationNamespace      = "nicat.verification.namespace"
	RuleNicatVerificationReportRequired = "nicat.verification.report.required"
	RuleNicatVerificationReportSingle   = "nicat.verification.report.single"
	RuleNicatVerificationServerAttrs    = "nicat.verification.report.serverattrs"
	RuleNicatVerificationResult         = "nicat.verification.result.values"
	RuleNicatVerificationDate           = "nicat.verification.date.notfuture"
	RuleNicatVerificationTokens         = "nicat.verification.token.lengths"
	RuleNicatVerificationStatus         = "nicat.verification.status.mapping"
	RuleNicatVerificationInfo           = "nicat.verification.info.contact"
	RuleNicatVerificationCaseInfo       = "nicat.verification.case.info"
	RuleNicatVerificationUpdateOnly     = "nicat.verification.update.reportonly"
	RuleNicatContactAutoHandle          = "nicat.contact.auto-handle"
	RuleNicatContactAuthInfoEmpty       = "nicat.contact.authinfo.empty"
	RuleNicatDeleteScheduled            = "nicat.delete.scheduled"
	RuleNicatWithdraw                   = "nicat.withdraw.command"
	RuleNicatWithdrawZD                 = "nicat.withdraw.zd"
)

// nicatHooks holds the nicat behaviour: the at-ext-verification-1.0 contact extension.
type nicatHooks struct{ baseHooks }

func tokenOK(s *string, maxLen int) bool {
	if s == nil {
		return true
	}
	n := utf8.RuneCountInString(*s)
	return n >= 1 && n <= maxLen
}

// report decodes and validates the verification element named local; (nil, nil) when absent.
func (nicatHooks) report(p *Profile, env Env, frame []byte, local string) (*store.VerificationReport, *result.Spec) {
	var v command.VerificationCreateUpdate
	if err := command.DecodeExtension(frame, local, command.NSNicatVerification, &v); err != nil {
		if errors.Is(err, command.ErrNoPayload) {
			return nil, nil
		}
		return nil, p.Reject(result.CodeSyntaxError, RuleNicatVerificationNamespace, "verification:"+local, "cannot decode verification:"+local)
	}
	switch {
	case len(v.Reports) == 0:
		return nil, p.Reject(result.CodeParamMissing, RuleNicatVerificationReportRequired, "verification:report", "create and update need exactly one report")
	case len(v.Reports) > 1:
		return nil, p.Reject(result.CodePolicyError, RuleNicatVerificationReportSingle, "verification:report", "at most one report per command")
	}
	r := v.Reports[0]
	if r.ReceivedDate != "" || r.ClID != "" {
		return nil, p.Reject(result.CodePolicyError, RuleNicatVerificationServerAttrs, "verification:report", "receivedDate and clID are set by the server")
	}
	if r.Result != "success" && r.Result != "failure" {
		return nil, p.Reject(result.CodeParamSyntax, RuleNicatVerificationResult, "verification:result", "result must be success or failure")
	}
	if r.VerificationDate == nil {
		return nil, p.Reject(result.CodeParamMissing, RuleNicatVerificationDate, "verification:verificationDate", "verificationDate is required")
	}
	date, err := time.Parse(time.RFC3339Nano, *r.VerificationDate)
	if err != nil {
		return nil, p.Reject(result.CodeParamSyntax, RuleNicatVerificationDate, "verification:verificationDate", "verificationDate must be an XML dateTime")
	}
	if date.After(env.Now) {
		return nil, p.Reject(result.CodePolicyError, RuleNicatVerificationDate, "verification:verificationDate", "verificationDate must not be in the future")
	}
	if !tokenOK(r.Method, 64) || !tokenOK(r.Agent, 64) || !tokenOK(r.Reference, 512) {
		return nil, p.Reject(result.CodeParamSyntax, RuleNicatVerificationTokens, "verification:report", "method and agent must be 1-64 characters, reference 1-512")
	}
	p.Fire(RuleNicatVerificationNamespace)
	out := &store.VerificationReport{Result: r.Result, VerificationDate: date}
	if r.Method != nil {
		out.Method = *r.Method
	}
	if r.Reference != nil {
		out.Reference = *r.Reference
	}
	if r.Agent != nil {
		out.Agent = *r.Agent
	}
	return out, nil
}

func (h nicatHooks) PreContactCreate(p *Profile, env Env, frame []byte, in *store.ContactCreate) *result.Spec {
	r, rej := h.report(p, env, frame, "create")
	if rej != nil {
		return rej
	}
	if r != nil {
		in.Verification = r
	}
	if c := p.Data().Contact; c != nil && in != nil {
		if a := c.AutoHandle; a != nil && strings.EqualFold(in.ID, "auto") {
			in.AutoID = &store.AutoIDSpec{Len: a.Length, Suffix: a.Suffix, Alphabet: a.Alphabet}
			p.Fire(RuleNicatContactAutoHandle)
		}
		if f := c.AllowEmptyAuthInfo; f != nil && f.Value && blankPW(in.AuthInfo) {
			empty := ""
			in.AuthInfo = &empty
			in.AllowEmptyAuthInfo = true
			p.Fire(RuleNicatContactAuthInfoEmpty)
		}
	}
	return nil
}

// blankPW reports whether a pw element is absent, empty or whitespace only.
func blankPW(pw *string) bool { return pw == nil || strings.TrimSpace(*pw) == "" }

func (h nicatHooks) PreContactUpdate(p *Profile, env Env, frame []byte, in *store.ContactUpdate) *result.Spec {
	r, rej := h.report(p, env, frame, "update")
	if rej != nil {
		return rej
	}
	if r != nil {
		p.Fire(RuleNicatVerificationUpdateOnly)
		in.Verification = r
	}
	if c := p.Data().Contact; c != nil && in != nil && in.Chg != nil && in.Chg.AuthInfo != nil {
		if f := c.AllowEmptyAuthInfo; f != nil && f.Value && blankPW(in.Chg.AuthInfo) {
			empty := ""
			in.Chg.AuthInfo = &empty
			in.Chg.AllowEmptyAuthInfo = true
			p.Fire(RuleNicatContactAuthInfoEmpty)
		}
	}
	return nil
}

// verificationStatus maps the stored report to the infData status value.
func verificationStatus(v *store.VerificationReport) string {
	switch {
	case v == nil:
		return "none"
	case v.Result == "success":
		return "verified"
	default:
		return "failed"
	}
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) //nolint:errcheck // strings.Builder never fails
	return b.String()
}

// PreDomainDelete reads at-ext-domain:delete. Without the extension, or with scheduledate "now", the delete is
// immediate (also overriding an earlier schedule); "expiration" schedules the delete at exDate (no cancel).
func (nicatHooks) PreDomainDelete(p *Profile, _ Env, frame []byte) (store.DeleteOptions, *result.Spec) {
	var d command.NicatDomainDelete
	if err := command.DecodeExtensionAny(frame, "delete", p.ExtNamespaces(command.NSNicatDomain), &d); err != nil {
		if errors.Is(err, command.ErrNoPayload) {
			return store.DeleteOptions{}, nil
		}
		return store.DeleteOptions{}, p.Reject(result.CodeSyntaxError, RuleNicatDeleteScheduled, "at-ext-domain:delete", "cannot decode at-ext-domain:delete")
	}
	if d.ScheduleDate == nil {
		return store.DeleteOptions{}, p.Reject(result.CodeParamMissing, RuleNicatDeleteScheduled, "at-ext-domain:scheduledate", "scheduledate is required")
	}
	switch *d.ScheduleDate {
	case "now":
		return store.DeleteOptions{}, nil
	case "expiration":
		p.Fire(RuleNicatDeleteScheduled)
		return store.DeleteOptions{AtExpiry: true}, nil
	}
	return store.DeleteOptions{}, p.Reject(result.CodeParamSyntax, RuleNicatDeleteScheduled, *d.ScheduleDate, "scheduledate must be now or expiration")
}

// ProfileCommand handles the nic.at withdraw frame (epp/extension/command/withdraw/domain:withdraw). Other frames
// are not handled so every profile still answers them as before.
func (nicatHooks) ProfileCommand(p *Profile, _ Env, frame []byte) (ProfileCmd, bool) {
	if !bytes.Contains(frame, []byte(command.NSNicatEPP)) {
		return ProfileCmd{}, false
	}
	w, err := command.DecodeNicatWithdraw(frame)
	if errors.Is(err, command.ErrNoPayload) {
		return ProfileCmd{}, false
	}
	cmd := ProfileCmd{Name: "nicat:withdraw", ClTRID: w.ClTRID, NS: command.NSNicatEPP}
	switch {
	case err != nil:
		cmd.Reject = p.Reject(result.CodeSyntaxError, RuleNicatWithdraw, "domain:withdraw", "cannot decode the withdraw command")
	case w.Name == nil || *w.Name == "":
		cmd.Reject = p.Reject(result.CodeParamMissing, RuleNicatWithdraw, "domain:name", "domain name is required")
	case w.ZD == nil:
		cmd.Reject = p.Reject(result.CodeParamMissing, RuleNicatWithdrawZD, "domain:zd", "domain:zd value is required")
	case *w.ZD != "0" && *w.ZD != "1":
		cmd.Reject = p.Reject(result.CodeParamSyntax, RuleNicatWithdrawZD, *w.ZD, "domain:zd value must be 0 or 1")
	default:
		name, zd := *w.Name, *w.ZD == "1"
		p.Fire(RuleNicatWithdraw)
		p.Fire(RuleNicatWithdrawZD)
		cmd.Run = func(reg *store.Registry, clID string) error {
			_, err := reg.WithdrawDomain(clID, name, zd)
			return err //nolint:wrapcheck // typed *store.Error is mapped to a result by the server
		}
	}
	return cmd, true
}

func (nicatHooks) ContactInfoExt(p *Profile, env Env, c store.Contact) string {
	if !env.CanEmit(command.NSNicatVerification) {
		return ""
	}
	p.Fire(RuleNicatVerificationInfo)
	p.Fire(RuleNicatVerificationStatus)
	var b strings.Builder
	b.WriteString(`<verification:infData xmlns:verification="` + command.NSNicatVerification + `">`)
	if v := c.Verification; v != nil {
		b.WriteString(`<verification:report receivedDate="` + v.ReceivedDate.UTC().Format(time.RFC3339) + `" clID="` + esc(v.ClID) + `">`)
		b.WriteString(`<verification:result>` + esc(v.Result) + `</verification:result>`)
		b.WriteString(`<verification:verificationDate>` + v.VerificationDate.UTC().Format(time.RFC3339) + `</verification:verificationDate>`)
		if v.Method != "" {
			b.WriteString(`<verification:method>` + esc(v.Method) + `</verification:method>`)
		}
		if v.Reference != "" {
			b.WriteString(`<verification:reference>` + esc(v.Reference) + `</verification:reference>`)
		}
		if v.Agent != "" {
			b.WriteString(`<verification:agent>` + esc(v.Agent) + `</verification:agent>`)
		}
		b.WriteString(`</verification:report>`)
	}
	if c.Case != nil {
		b.WriteString(`<verification:status s="` + caseStatus(c.Case.Held) + `"/>`)
		b.WriteString(`<verification:actionDate>` + c.Case.ActionDate.UTC().Format(time.RFC3339) + `</verification:actionDate>`)
	} else {
		b.WriteString(`<verification:status s="` + verificationStatus(c.Verification) + `"/>`)
	}
	b.WriteString(`</verification:infData>`)
	return b.String()
}

func caseStatus(held bool) string {
	if held {
		return "serverHold"
	}
	return "pending"
}

// DomainInfoExt shows an open verification case: status pending or serverHold and the next action date.
func (nicatHooks) DomainInfoExt(p *Profile, env Env, v store.DomainView) string {
	if v.Case == nil || !env.CanEmit(command.NSNicatVerification) {
		return ""
	}
	p.Fire(RuleNicatVerificationCaseInfo)
	return `<verification:infData xmlns:verification="` + command.NSNicatVerification + `"><verification:status s="` + caseStatus(v.Case.Held) +
		`"/><verification:actionDate>` + v.Case.ActionDate.UTC().Format(time.RFC3339) + `</verification:actionDate></verification:infData>`
}

// PollFormat renders verification_open and verification_delete as an at-ext-message-1.0 message in resData.
func (nicatHooks) PollFormat(p *Profile, ev store.PollEventData) (store.PollPayload, bool) {
	if p.data.PollFormat == nil {
		return store.PollPayload{}, false
	}
	c, ok := p.data.PollFormat.Classes[ev.Class]
	if !ok {
		return store.PollPayload{}, false
	}
	var b strings.Builder
	b.WriteString(`<message xmlns="http://www.nic.at/xsd/at-ext-message-1.0" type="` + esc(c.Type) + `"><desc>` + esc(ev.Text) + `</desc><data>`)
	b.WriteString(`<entry name="domain">` + esc(ev.Domain) + `</entry>`)
	if ev.Class == "verification_open" && !ev.Deactivate.IsZero() {
		b.WriteString(`<entry name="actiondate">` + ev.Deactivate.UTC().Format("2006-01-02T15:04:05Z") + `</entry>`)
	}
	b.WriteString(`</data></message>`)
	return store.PollPayload{ResData: b.String(), ReplaceResData: true}, true
}
