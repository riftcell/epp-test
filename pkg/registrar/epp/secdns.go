package epp

import (
	"context"
	"fmt"
	"net"
	"slices"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
	"github.com/riftcell/epp-test/pkg/registrar"
)

var _ registrar.SecDNSManager = (*GenericEPPAdapter)(nil)

// requireExt fails fast with registrar.ErrUnsupported when uri was not
// negotiated at login. Nothing is sent and no reconnect happens.
func (a *GenericEPPAdapter) requireExt(uri string) error {
	a.mu.Lock()
	ok := slices.Contains(a.advertisedExt, uri)
	a.mu.Unlock()
	if ok {
		return nil
	}
	return fmt.Errorf("%w: extension %s was not negotiated at login; add it to this registrar's `extensions:` in the config (the server must also advertise it)", registrar.ErrUnsupported, uri)
}

func toWireDS(in []registrar.DSData) []eppxml.SecDNSDSData {
	out := make([]eppxml.SecDNSDSData, 0, len(in))
	for _, d := range in {
		out = append(out, eppxml.SecDNSDSData{KeyTag: d.KeyTag, Alg: d.Alg, DigestType: d.DigestType, Digest: d.Digest})
	}
	return out
}

func secdnsCreateXML(c *registrar.SecDNSCreate) eppxml.SecDNSCreate {
	return eppxml.SecDNSCreate{MaxSigLife: c.MaxSigLife, DSData: toWireDS(c.DS)}
}

func secdnsUpdateXML(req registrar.SecDNSUpdate) eppxml.SecDNSUpdate {
	u := eppxml.SecDNSUpdate{}
	if req.Urgent {
		u.Urgent = "true"
	}
	switch {
	case req.RemAll:
		u.Rem = &eppxml.SecDNSRem{All: "true"}
	case len(req.Rem) > 0:
		u.Rem = &eppxml.SecDNSRem{DSData: toWireDS(req.Rem)}
	}
	if len(req.Add) > 0 {
		u.Add = &eppxml.SecDNSAdd{DSData: toWireDS(req.Add)}
	}
	if req.MaxSigLife > 0 {
		u.Chg = &eppxml.SecDNSChg{MaxSigLife: req.MaxSigLife}
	}
	return u
}

// UpdateSecDNS sends a domain:update carrying only a secDNS:update extension.
// Order: validate, normalise, opt-in check, then connect (nothing is sent on
// any earlier failure).
func (a *GenericEPPAdapter) UpdateSecDNS(ctx context.Context, req registrar.SecDNSUpdate) (registrar.DomainResult, error) {
	if err := req.Validate(); err != nil {
		return registrar.DomainResult{}, err //nolint:wrapcheck // *EPPError{Code:2005} carries full context
	}
	name, err := registrar.NormalizeToACE(req.Name)
	if err != nil {
		return registrar.DomainResult{}, err //nolint:wrapcheck // *EPPError{Code:2005} carries full context
	}
	if err := a.requireExt(registrar.SecDNSNS); err != nil {
		return registrar.DomainResult{}, err //nolint:wrapcheck // wraps registrar.ErrUnsupported with actionable text
	}

	err = a.withConn(ctx, func(conn net.Conn) error {
		clTRID := a.nextClTRID()
		var encErr error
		extBytes, err := buildExtensionBytes(func(e *nbioxml.Encoder) {
			encErr = e.Encode(secdnsUpdateXML(req))
		})
		if err != nil {
			return fmt.Errorf("epp: domain:update: build extension: %w", err)
		}
		if encErr != nil {
			return fmt.Errorf("epp: domain:update: secDNS: %w", encErr)
		}

		env := eppxml.EPPEnvelope{Command: &eppxml.EPPCommand{
			Update:    &eppxml.Update{Domain: &eppxml.DomainUpdateCommand{Name: name}},
			Extension: &eppxml.RawExtension{Inner: extBytes},
			ClTRID:    clTRID,
		}}
		envResp, err := a.sendAndReceive(conn, env)
		if err != nil {
			return fmt.Errorf("epp: domain:update: %w", err)
		}
		if envResp.Response == nil {
			return fmt.Errorf("epp: domain:update: response missing <epp:response>")
		}
		return a.resultToError(envResp.Response.Result, "domain:update")
	})
	if err != nil {
		return registrar.DomainResult{}, err
	}
	return registrar.DomainResult{Name: name}, nil
}
