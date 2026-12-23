package eppsim

import (
	"errors"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// objectSpec runs a stateful object command against the session registry. ok is false only when the session
// has no registry.
func (s *Server) objectSpec(sess *session, res command.Result, frame []byte) (spec result.Spec, ok bool) {
	if sess.reg == nil {
		return result.Spec{}, false
	}
	switch res.Name {
	case "domain:check":
		results := sess.reg.CheckDomains(res.Names)
		ext, rej := s.prof.DomainCheckExt(s.profileEnv(sess), frame, results)
		if rej != nil {
			return *rej, true
		}
		return result.Spec{Code: result.CodeSuccess, ResData: chkData("domain", command.NSDomain, "name", results), Ext: ext}, true
	case "domain:create":
		return s.domainCreate(sess, res, frame), true
	case "domain:info":
		return s.domainInfo(sess, frame), true
	case "domain:update":
		return s.domainUpdate(sess, res, frame), true
	case "domain:renew":
		return s.domainRenew(sess, res, frame), true
	case "domain:delete":
		return s.domainDelete(sess, frame), true
	case "contact:check":
		return result.Spec{Code: result.CodeSuccess, ResData: chkData("contact", command.NSContact, "id", sess.reg.CheckContacts(res.Names))}, true
	case "contact:create":
		return s.contactCreate(sess, frame), true
	case "contact:info":
		return s.contactInfo(sess, frame), true
	case "contact:update":
		return s.contactUpdate(sess, frame), true
	case "contact:delete":
		return s.contactDelete(sess, frame), true
	case "host:check":
		return result.Spec{Code: result.CodeSuccess, ResData: chkData("host", command.NSHost, "name", sess.reg.CheckHosts(res.Names))}, true
	case "host:create":
		return s.hostCreate(sess, frame), true
	case "host:info":
		return s.hostInfo(sess, frame), true
	case "host:update":
		return s.hostUpdate(sess, frame), true
	case "host:delete":
		return s.hostDelete(sess, frame), true
	case "domain:transfer":
		return s.domainTransfer(sess, res, frame), true
	case "contact:transfer":
		if sess.reg.ContactTransferEnabled() {
			return s.contactTransfer(sess, res, frame), true
		}
		return result.Spec{Code: result.CodeUnimplementedCommand, Value: res.Name, Reason: "contact and host transfer are not supported; only domain transfer is implemented"}, true
	case "host:transfer":
		return result.Spec{Code: result.CodeUnimplementedCommand, Value: res.Name, Reason: "contact and host transfer are not supported; only domain transfer is implemented"}, true
	default:
		return result.Spec{}, false
	}
}

// decodeErrSpec maps a payload decode failure (frame already passed Parse guards) to 2001.
func decodeErrSpec(name string, _ error) result.Spec {
	return result.Spec{Code: result.CodeSyntaxError, Value: name, Reason: "cannot decode " + name + " payload"}
}

// storeErrSpec maps a store error to its result code (single mapping point).
func storeErrSpec(err error) result.Spec {
	var se *store.Error
	if !errors.As(err, &se) {
		return result.Spec{Code: result.CodeCommandFailed, Reason: "internal error"}
	}
	code := result.CodeCommandFailed
	switch se.Kind {
	case store.KindExists:
		code = result.CodeObjectExists
	case store.KindNotFound:
		code = result.CodeObjectDoesNotExist
	case store.KindNotSponsor:
		code = result.CodeAuthorizationError
	case store.KindMissing:
		code = result.CodeParamMissing
	case store.KindSyntax:
		code = result.CodeParamSyntax
	case store.KindCommandSyntax:
		code = result.CodeSyntaxError
	case store.KindRange:
		code = result.CodeParamRange
	case store.KindPolicy:
		code = result.CodePolicyError
	case store.KindAssociation:
		code = result.CodeAssociationProhibits
	case store.KindAuthInfo:
		code = result.CodeInvalidAuthInfo
	case store.KindLimit:
		code = result.CodeCommandFailed
	case store.KindProhibited:
		code = result.CodeStatusProhibits
	case store.KindUnimplemented:
		code = result.CodeUnimplementedOption
	case store.KindNotEligible:
		code = result.CodeNotEligibleForTransfer
	case store.KindPendingTransfer:
		code = result.CodePendingTransfer
	case store.KindNotPending:
		code = result.CodeNotPendingTransfer
	}
	return result.Spec{Code: code, Value: se.Value, Reason: se.Reason}
}
