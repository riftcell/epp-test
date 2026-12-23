package eppmock

import (
	"context"
	"fmt"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
)

// Metrics returns the raw Prometheus text from GET /metrics on the admin listener (OBS-04, D-10). It needs WithAdmin and an image >= 1.4.0 and returns the body unparsed. The body is capped at 1 MiB by the shared admin client.
func (c *EPPContainer) Metrics(ctx context.Context) ([]byte, error) {
	if c == nil || !c.admin {
		return nil, ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"Metrics"}); err != nil {
			return nil, err
		}
	}
	cl, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	b, err := cl.Metrics(ctx)
	if err != nil {
		return nil, fmt.Errorf("eppmock: %w", err)
	}
	return b, nil
}

// Latency returns the command latency histograms parsed from GET /metrics (epp_mock_command_duration_seconds).
// It needs WithAdmin and an image >= 1.5.0. Metrics(ctx) still returns the raw text.
func (c *EPPContainer) Latency(ctx context.Context) (adminclient.LatencySnapshot, error) {
	if c == nil || !c.admin {
		return adminclient.LatencySnapshot{}, ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"Latency"}); err != nil {
			return adminclient.LatencySnapshot{}, err
		}
	}
	cl, err := c.client(ctx)
	if err != nil {
		return adminclient.LatencySnapshot{}, err
	}
	b, err := cl.Metrics(ctx)
	if err != nil {
		return adminclient.LatencySnapshot{}, fmt.Errorf("eppmock: %w", err)
	}
	snap, err := adminclient.ParseLatency(b)
	if err != nil {
		return adminclient.LatencySnapshot{}, fmt.Errorf("eppmock: parse latency: %w", err)
	}
	return snap, nil
}
