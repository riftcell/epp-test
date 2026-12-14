package profile

import (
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
	RuleNicatVerificationUpdateOnly     = "nicat.verification.update.reportonly"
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
	return nil
}

func (h nicatHooks) PreContactUpdate(p *Profile, env Env, frame []byte, in *store.ContactUpdate) *result.Spec {
	r, rej := h.report(p, env, frame, "update")
	if rej != nil {
		return rej
	}
	if r != nil {
		p.Fire(RuleNicatVerificationUpdateOnly)
		in.Verification = r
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
	b.WriteString(`<verification:status s="` + verificationStatus(c.Verification) + `"/></verification:infData>`)
	return b.String()
}
