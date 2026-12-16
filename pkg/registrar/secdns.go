package registrar

import (
	"context"
	"encoding/hex"
	"fmt"
)

// DSData is one DS record (RFC 5910 dsData). Fields are int so range checks
// can report EPP 2005 instead of silently wrapping.
type DSData struct {
	KeyTag     int    `mapstructure:"key_tag"`
	Alg        int    `mapstructure:"alg"`
	DigestType int    `mapstructure:"digest_type"`
	Digest     string `mapstructure:"digest"`
}

// SecDNSCreate carries DS data for a domain:create extension.
type SecDNSCreate struct {
	DS         []DSData `mapstructure:"ds"`
	MaxSigLife int      `mapstructure:"max_sig_life"` // 0 = omit
}

// SecDNSUpdate describes a secDNS:update extension on a domain:update.
type SecDNSUpdate struct {
	Name       string   `mapstructure:"name"`
	Add        []DSData `mapstructure:"add"`
	Rem        []DSData `mapstructure:"rem"`
	RemAll     bool     `mapstructure:"rem_all"`
	MaxSigLife int      `mapstructure:"max_sig_life"` // >0 sends secDNS:chg/maxSigLife
	Urgent     bool     `mapstructure:"urgent"`
}

// SecDNSInfo is the parsed secDNS:infData of a domain:info response.
type SecDNSInfo struct {
	MaxSigLife int
	DS         []DSData
}

// SecDNSManager is an optional interface. Find it by type assertion
// (reg.(registrar.SecDNSManager)); the Registrar interface is unchanged.
// DS interface only; keyData is not supported.
type SecDNSManager interface {
	UpdateSecDNS(ctx context.Context, req SecDNSUpdate) (DomainResult, error)
}

func secdnsErr(format string, args ...any) error {
	return &EPPError{Code: 2005, Message: fmt.Sprintf(format, args...)}
}

func (d DSData) validate() error {
	if d.KeyTag < 0 || d.KeyTag > 65535 {
		return secdnsErr("secDNS keyTag %d out of range 0-65535", d.KeyTag)
	}
	if d.Alg < 0 || d.Alg > 255 {
		return secdnsErr("secDNS alg %d out of range 0-255", d.Alg)
	}
	if d.DigestType < 0 || d.DigestType > 255 {
		return secdnsErr("secDNS digestType %d out of range 0-255", d.DigestType)
	}
	if d.Digest == "" {
		return secdnsErr("secDNS digest must not be empty")
	}
	if _, err := hex.DecodeString(d.Digest); err != nil {
		return secdnsErr("secDNS digest is not valid hex: %v", err)
	}
	return nil
}

func validateDS(list []DSData) error {
	for _, d := range list {
		if err := d.validate(); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks the create payload; returns *EPPError{2005} on violation.
func (c SecDNSCreate) Validate() error {
	if len(c.DS) == 0 {
		return secdnsErr("secDNS create requires at least one DS record")
	}
	if c.MaxSigLife < 0 {
		return secdnsErr("secDNS maxSigLife %d must not be negative", c.MaxSigLife)
	}
	return validateDS(c.DS)
}

// Validate checks the update payload; returns *EPPError{2005} on violation.
func (u SecDNSUpdate) Validate() error {
	if u.Name == "" {
		return secdnsErr("secDNS update name must not be empty")
	}
	if len(u.Add) == 0 && len(u.Rem) == 0 && !u.RemAll && u.MaxSigLife <= 0 {
		return secdnsErr("secDNS update has no add, rem, rem_all or max_sig_life")
	}
	if u.RemAll && len(u.Rem) > 0 {
		return secdnsErr("secDNS update: rem_all cannot be combined with rem")
	}
	if err := validateDS(u.Add); err != nil {
		return err
	}
	return validateDS(u.Rem)
}
