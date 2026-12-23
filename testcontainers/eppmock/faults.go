package eppmock

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/riftcell/epp-test/pkg/fault"
	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
)

// gate returns ErrImageTooOld when the recorded image label is below the minimum for name. Every endpoint behind
// these helpers (faults, CA, settle, sessions, password, per-registrar reset) first shipped in 1.5.0; none of the
// routes exist in the v1.4.0 server.
func (c *EPPContainer) gate(name string) error {
	if c.labelKnown {
		return checkImageVersion(c.image, c.imageLabel, []string{name})
	}
	return nil
}

// faultClient builds the admin client.
func (c *EPPContainer) faultClient(ctx context.Context) (*adminclient.Client, error) {
	return c.client(ctx)
}

// Faults returns the fault profile currently active on the server. It needs WithAdmin and a server image >= 1.5.0.
func (c *EPPContainer) Faults(ctx context.Context) (fault.FaultProfile, error) {
	if err := c.gate("Faults"); err != nil {
		return fault.FaultProfile{}, err
	}
	var p fault.FaultProfile
	cl, err := c.faultClient(ctx)
	if err != nil {
		return p, err
	}
	raw, err := cl.Faults(ctx)
	if err != nil {
		return p, fmt.Errorf("eppmock: %w", err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("eppmock: decode fault profile: %w", err)
	}
	return p, nil
}

// SetFaults replaces the server's fault profile with p (sent as JSON). The new profile applies to connections opened
// afterwards; existing connections keep the profile they started with. Reset does not clear faults. A profile the
// server rejects (HTTP 400) is returned as an error containing the server's message.
func (c *EPPContainer) SetFaults(ctx context.Context, p fault.FaultProfile) error {
	if err := c.gate("SetFaults"); err != nil {
		return err
	}
	body, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("eppmock: encode fault profile: %w", err)
	}
	return c.putFaults(ctx, body, "application/json")
}

// SetFaultsYAML is SetFaults for a raw YAML profile document. The same semantics apply.
func (c *EPPContainer) SetFaultsYAML(ctx context.Context, yaml string) error {
	if err := c.gate("SetFaultsYAML"); err != nil {
		return err
	}
	return c.putFaults(ctx, []byte(yaml), "application/yaml")
}

func (c *EPPContainer) putFaults(ctx context.Context, body []byte, contentType string) error {
	cl, err := c.faultClient(ctx)
	if err != nil {
		return err
	}
	if _, err := cl.SetFaults(ctx, body, contentType); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// ClearFaults removes the fault profile; connections opened afterwards behave normally.
func (c *EPPContainer) ClearFaults(ctx context.Context) error {
	if err := c.gate("ClearFaults"); err != nil {
		return err
	}
	cl, err := c.faultClient(ctx)
	if err != nil {
		return err
	}
	if err := cl.ClearFaults(ctx); err != nil {
		return fmt.Errorf("eppmock: %w", err)
	}
	return nil
}

// CA returns the PEM of the CA that signed the server's TLS certificate (GET /ca.pem). It errors with the server's
// 404 message when the server uses a fixed certificate pair instead of a generated CA.
func (c *EPPContainer) CA(ctx context.Context) ([]byte, error) {
	if err := c.gate("CA"); err != nil {
		return nil, err
	}
	cl, err := c.faultClient(ctx)
	if err != nil {
		return nil, err
	}
	b, err := cl.CA(ctx)
	if err != nil {
		return nil, fmt.Errorf("eppmock: %w", err)
	}
	return b, nil
}

// CAPool returns a certificate pool holding the server CA, ready for tls.Config.RootCAs.
func (c *EPPContainer) CAPool(ctx context.Context) (*x509.CertPool, error) {
	pem, err := c.CA(ctx)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("eppmock: CA response contains no valid PEM certificate")
	}
	return pool, nil
}
