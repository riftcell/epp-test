//go:build docker

package eppmock_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

func TestAdminHelpersDocker(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)), eppmock.WithMode(eppmock.ModeStateful), eppmock.WithAdmin())
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}

	base := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := c.SetClock(ctx, base)
	if err != nil || !got.Equal(base) {
		t.Fatalf("SetClock = %v, %v; want %v", got, err, base)
	}
	got, err = c.Advance(ctx, time.Minute)
	if want := base.Add(time.Minute); err != nil || !got.Equal(want) {
		t.Fatalf("Advance = %v, %v; want %v", got, err, want)
	}
	prev := got
	got, err = c.AdvanceBy(ctx, "+1y")
	if err != nil || !got.After(prev) {
		t.Fatalf("AdvanceBy = %v, %v; want after %v", got, err, prev)
	}
	id, err := c.Enqueue(ctx, "smoke-reg", "hello")
	if err != nil || id == "" {
		t.Fatalf("Enqueue = %q, %v", id, err)
	}
	raw, err := c.RegistryState(ctx, "smoke-reg")
	if err != nil || !json.Valid(raw) {
		t.Fatalf("RegistryState = %s, %v", raw, err)
	}
	if err := c.Reset(ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	// Without WithAdmin every helper reports ErrAdminDisabled.
	plain, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)), eppmock.WithMode(eppmock.ModeStateful))
	if plain != nil {
		testcontainers.CleanupContainer(t, plain)
	}
	if err != nil {
		t.Fatalf("RunEPP (no admin): %v", err)
	}
	if _, err := plain.Advance(ctx, time.Minute); !errors.Is(err, eppmock.ErrAdminDisabled) {
		t.Fatalf("Advance without admin = %v; want ErrAdminDisabled", err)
	}
	if _, err := plain.RegistryState(ctx, ""); !errors.Is(err, eppmock.ErrAdminDisabled) {
		t.Fatalf("RegistryState without admin = %v; want ErrAdminDisabled", err)
	}
}

func TestFaultAndCAHelpersDocker(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)), eppmock.WithMode(eppmock.ModeStateful), eppmock.WithAdmin())
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	if err := c.SetFaults(ctx, fault.FaultProfile{ResponseDelay: "10ms"}); err != nil {
		t.Fatalf("SetFaults: %v", err)
	}
	p, err := c.Faults(ctx)
	if err != nil || p.ResponseDelay != "10ms" {
		t.Fatalf("Faults = %+v, %v", p, err)
	}
	if err := c.ClearFaults(ctx); err != nil {
		t.Fatalf("ClearFaults: %v", err)
	}
	if _, err := c.CAPool(ctx); err != nil {
		t.Fatalf("CAPool: %v", err)
	}
}
