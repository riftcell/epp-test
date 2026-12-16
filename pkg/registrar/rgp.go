package registrar

import (
	"context"
	"time"
)

// Default RFC 3915 restore report statements.
// Assumption: wording is from memory of RFC 3915 section 3.3.
const (
	DefaultRestoreStatement1 = "This registrar has not restored the Registered Name in order to assume the rights to use or sell the Registered Name for itself or for any third party."
	DefaultRestoreStatement2 = "The information in this report is true to best of this registrar's knowledge, and this registrar acknowledges that intentionally supplying false information in this report shall constitute an incurable material breach of the Registry-Registrar Agreement."
)

// RestoreReport is the content of an rgp:restore op="report".
// Callers (or scenario YAML) must supply PreData, PostData, DelTime and
// ResReason because the mock requires them; WithDefaults never fills them.
type RestoreReport struct {
	PreData, PostData string
	DelTime, ResTime  time.Time
	ResReason         string
	Statements        [2]string
	Other             string
}

// RGPRestorer is an optional interface found by type assertion.
type RGPRestorer interface {
	RestoreRequest(ctx context.Context, name string) (DomainResult, error)
	RestoreReport(ctx context.Context, name string, r RestoreReport) (DomainResult, error)
}

// WithDefaults returns a copy with a zero ResTime set to now (UTC) and empty
// statements replaced by the RFC defaults. Other fields are untouched.
func (r RestoreReport) WithDefaults(now time.Time) RestoreReport {
	if r.ResTime.IsZero() {
		r.ResTime = now.UTC()
	}
	if r.Statements[0] == "" {
		r.Statements[0] = DefaultRestoreStatement1
	}
	if r.Statements[1] == "" {
		r.Statements[1] = DefaultRestoreStatement2
	}
	return r
}
