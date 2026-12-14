package profile

import (
	"errors"
	"strings"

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
	if err := command.DecodeExtension(frame, "create", command.NSEuridContactExt, &c); err != nil {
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
