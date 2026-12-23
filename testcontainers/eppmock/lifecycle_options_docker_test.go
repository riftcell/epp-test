//go:build docker

package eppmock_test

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

func TestLifecycleOptionsDocker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	cases := map[string][]eppmock.Option{
		"stateful": {
			eppmock.WithMode(eppmock.ModeStateful), eppmock.WithClock(eppmock.ClockFrozen),
			eppmock.WithRGP(eppmock.RGPPeriods{Redemption: time.Hour}),
			eppmock.WithTransferWindow(30 * time.Second), eppmock.WithAdmin(),
		},
		"stateless": {eppmock.WithMode(eppmock.ModeStateless), eppmock.WithRGP(eppmock.RGPPeriods{})},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			c, err := eppmock.RunEPP(ctx, append([]eppmock.Option{eppmock.WithImage(testImage(t))}, opts...)...)
			testcontainers.CleanupContainer(t, c)
			if err != nil {
				t.Fatalf("RunEPP: %v", err)
			}
			if !c.IsRunning() {
				t.Error("container not running")
			}
		})
	}
}

func TestGraceOptionsDocker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)),
		eppmock.WithRGP(eppmock.RGPPeriods{}), eppmock.WithGrace(eppmock.GracePeriods{Add: time.Hour}),
		eppmock.WithExdateMode(eppmock.ExdateAutoRenew), eppmock.WithPollEvents(eppmock.PollAll))
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	if !c.IsRunning() {
		t.Error("container not running")
	}
}

// TestLifecycleDefaultsInternetXDocker starts the server with the lifecycle-defaults switch and with GraceNone
// overriding one default; it skips against images older than 1.5.0.
func TestLifecycleDefaultsInternetXDocker(t *testing.T) {
	cases := map[string][]eppmock.Option{
		"defaults": {
			eppmock.WithMode(eppmock.ModeStateful), eppmock.WithProfile(eppmock.ProfileInternetX),
			eppmock.WithLifecycleDefaults(), eppmock.WithClockStart(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
		},
		"add grace none": {
			eppmock.WithMode(eppmock.ModeStateful), eppmock.WithProfile(eppmock.ProfileInternetX),
			eppmock.WithLifecycleDefaults(), eppmock.WithClockStart(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
			eppmock.WithRGP(eppmock.RGPPeriods{}), eppmock.WithGrace(eppmock.GracePeriods{Add: eppmock.GraceNone}),
		},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := startEPP15(t, opts...)
			if !c.IsRunning() {
				t.Error("container not running")
			}
		})
	}
}
