package profile

import (
	"errors"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// RuleEuridContactType is the ledger id of the contact-ext type rule (guess).
const RuleEuridContactType = "eurid.contact.type"

// euridHooks holds the eurid behaviour: a contact-ext type check on contact:create (D-18, create only).
type euridHooks struct{ baseHooks }

// PreContactCreate validates the contact-ext type. The type is validated only, not stored (D-18 scope).
func (euridHooks) PreContactCreate(p *Profile, _ Env, frame []byte, _ *store.ContactCreate) *result.Spec {
	var c command.EuridContactExtCreate
	if err := command.DecodeExtensionAny(frame, "create", p.ExtNamespaces(command.NSEuridContactExt), &c); err != nil {
		if !errors.Is(err, command.ErrNoPayload) {
			return p.Reject(result.CodeSyntaxError, RuleEuridContactType, "contact-ext:create", "cannot decode contact-ext:create")
		}
		return p.Reject(result.CodeParamMissing, RuleEuridContactType, "contact-ext:type", "contact-ext type is required")
	}
	if c.Type == nil || *c.Type == "" {
		return p.Reject(result.CodeParamMissing, RuleEuridContactType, "contact-ext:type", "contact-ext type is required")
	}
	var allowed []string
	if d := p.Data(); d.Contact != nil && d.Contact.Types != nil {
		allowed = d.Contact.Types.Values
	}
	for _, v := range allowed {
		if v == *c.Type {
			p.Fire(RuleEuridContactType)
			return nil
		}
	}
	list := strings.Join(allowed, ", ")
	if i := strings.LastIndex(list, ", "); i >= 0 {
		list = list[:i] + " or " + list[i+2:]
	}
	return p.Reject(result.CodePolicyError, RuleEuridContactType, *c.Type, "contact-ext type must be "+list)
}

// Ledger ids of the eurid domain delete, restore and purge rules (all guess).
const (
	RuleEuridDelSchedule = "eurid.delete.schedule"
	RuleEuridDelCancel   = "eurid.delete.cancel"
	RuleEuridPollPurge   = "eurid.poll.quarantine-purge"
)

// PreDomainDelete reads domain-ext:delete. Frame-level errors are answered before any store state is touched.
func (euridHooks) PreDomainDelete(p *Profile, _ Env, frame []byte) (store.DeleteOptions, *result.Spec) {
	var d command.EuridDomainDelete
	if err := command.DecodeExtensionAny(frame, "delete", p.ExtNamespaces(command.NSEuridDomainExt), &d); err != nil {
		if errors.Is(err, command.ErrNoPayload) {
			return store.DeleteOptions{}, nil
		}
		return store.DeleteOptions{}, p.Reject(result.CodeSyntaxError, RuleEuridDelSchedule, "domain-ext:delete", "cannot decode domain-ext:delete")
	}
	switch {
	case d.Schedule != nil && d.Cancel != nil:
		return store.DeleteOptions{}, p.Reject(result.CodeSyntaxError, RuleEuridDelSchedule, "domain-ext:delete", "schedule and cancel cannot be combined")
	case d.Cancel != nil:
		p.Fire(RuleEuridDelCancel)
		return store.DeleteOptions{Cancel: true}, nil
	case d.Schedule == nil || d.Schedule.DelDate == nil || *d.Schedule.DelDate == "":
		return store.DeleteOptions{}, p.Reject(result.CodeParamMissing, RuleEuridDelSchedule, "domain-ext:delDate", "delDate is required")
	}
	raw := *d.Schedule.DelDate
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return store.DeleteOptions{}, p.Reject(result.CodeParamSyntax, RuleEuridDelSchedule, raw, "delDate must be a date (YYYY-MM-DD) or RFC 3339 time")
	}
	t = t.UTC()
	p.Fire(RuleEuridDelSchedule)
	return store.DeleteOptions{Schedule: &t}, nil
}

// DomainInfoExt renders domain-ext:infData for a scheduled or quarantined domain, in the namespace form the
// session declared.
func (euridHooks) DomainInfoExt(_ *Profile, env Env, v store.DomainView) string {
	if v.ScheduledDelete.IsZero() && !v.Quarantined {
		return ""
	}
	canon := command.NSEuridDomainExt
	form := ""
	if env.ExtForm != nil {
		form = env.ExtForm(canon)
	}
	if form == "" {
		if !env.CanEmit(canon) {
			return ""
		}
		form = canon
	}
	var b strings.Builder
	b.WriteString(`<domain-ext:infData xmlns:domain-ext="` + form + `">`)
	if v.Quarantined {
		b.WriteString(`<domain-ext:quarantined>true</domain-ext:quarantined>`)
		b.WriteString(`<domain-ext:availableDate>` + v.QuarantineEnd.UTC().Format(time.RFC3339) + `</domain-ext:availableDate>`)
		b.WriteString(`<domain-ext:deletionDate>` + v.QuarantineStart.UTC().Format(time.RFC3339) + `</domain-ext:deletionDate>`)
	} else {
		b.WriteString(`<domain-ext:deletionDate>` + v.ScheduledDelete.UTC().Format(time.RFC3339) + `</domain-ext:deletionDate>`)
	}
	b.WriteString(`</domain-ext:infData>`)
	return b.String()
}

// PollFormat renders mapped classes as a poll-1.2:pollData element in resData; values come from the profile data.
func (euridHooks) PollFormat(p *Profile, ev store.PollEventData) (store.PollPayload, bool) {
	if p.data.PollFormat == nil {
		return store.PollPayload{}, false
	}
	c, ok := p.data.PollFormat.Classes[ev.Class]
	if !ok {
		return store.PollPayload{}, false
	}
	name := esc(ev.Domain)
	if ev.Transfer != nil && ev.Transfer.Name != "" {
		name = esc(ev.Transfer.Name)
	}
	const ns = "poll-1.2"
	el := func(n, v string) string { return "<" + ns + ":" + n + ">" + v + "</" + ns + ":" + n + ">" }
	res := `<poll-1.2:pollData xmlns:poll-1.2="http://www.eurid.eu/xml/epp/poll-1.2">` +
		el("context", esc(c.Context)) + el("objectType", "DOMAIN") + el("object", name) + el("objectUnicode", name) +
		el("action", esc(c.Action)) + el("code", esc(c.Code)) + el("detail", esc(ev.Text)) + `</poll-1.2:pollData>`
	return store.PollPayload{ResData: res, ReplaceResData: true}, true
}
