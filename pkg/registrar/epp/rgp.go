package epp

import (
	"context"
	"fmt"
	"net"
	"time"

	nbioxml "github.com/riftcell/epp-test/internal/xmlns"

	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
	"github.com/riftcell/epp-test/pkg/registrar"
)

var _ registrar.RGPRestorer = (*GenericEPPAdapter)(nil)

func (a *GenericEPPAdapter) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// RestoreRequest sends an RFC 3915 restore request for a domain in redemption.
func (a *GenericEPPAdapter) RestoreRequest(ctx context.Context, name string) (registrar.DomainResult, error) {
	return a.restore(ctx, name, "request", nil)
}

// RestoreReport sends an RFC 3915 restore report. Zero ResTime and empty
// statements are defaulted (see RestoreReport.WithDefaults).
func (a *GenericEPPAdapter) RestoreReport(ctx context.Context, name string, r registrar.RestoreReport) (registrar.DomainResult, error) {
	r = r.WithDefaults(a.clock())
	fmtTime := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	rep := &eppxml.RGPReport{
		PreData:   r.PreData,
		PostData:  r.PostData,
		DelTime:   fmtTime(r.DelTime),
		ResTime:   fmtTime(r.ResTime),
		ResReason: r.ResReason,
		Other:     r.Other,
		Statements: []eppxml.RGPStatement{
			{Lang: "en", Value: r.Statements[0]},
			{Lang: "en", Value: r.Statements[1]},
		},
	}
	return a.restore(ctx, name, "report", rep)
}

func (a *GenericEPPAdapter) restore(ctx context.Context, name, op string, report *eppxml.RGPReport) (registrar.DomainResult, error) {
	ace, err := registrar.NormalizeToACE(name)
	if err != nil {
		return registrar.DomainResult{}, err //nolint:wrapcheck // *EPPError{Code:2005} carries full context
	}
	if err := a.requireExt(registrar.RGPNS); err != nil {
		return registrar.DomainResult{}, err //nolint:wrapcheck // wraps registrar.ErrUnsupported with actionable text
	}

	var result registrar.DomainResult
	err = a.withConn(ctx, func(conn net.Conn) error {
		clTRID := a.nextClTRID()
		cmd := &eppxml.DomainUpdateCommand{Name: ace, Chg: &eppxml.DomainUpdateChg{}}
		var encErr error
		extBytes, err := buildExtensionBytes(func(e *nbioxml.Encoder) {
			encErr = e.Encode(eppxml.RGPUpdate{Restore: eppxml.RGPRestore{Op: op, Report: report}})
		})
		if err != nil {
			return fmt.Errorf("epp: domain:update: build extension: %w", err)
		}
		if encErr != nil {
			return fmt.Errorf("epp: domain:update: rgp: %w", encErr)
		}
		env := eppxml.EPPEnvelope{Command: &eppxml.EPPCommand{
			Update:    &eppxml.Update{Domain: cmd},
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
		if err := a.resultToError(envResp.Response.Result, "domain:update"); err != nil {
			return err
		}
		result = registrar.DomainResult{Name: ace}
		if _, _, up, perr := parseResponseExtension(envResp.Response.Extension); perr == nil && len(up) > 0 {
			result.RGPStatus = up
		}
		return nil
	})
	if err != nil {
		return registrar.DomainResult{}, err
	}
	return result, nil
}
