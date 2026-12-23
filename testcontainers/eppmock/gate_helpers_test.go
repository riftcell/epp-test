//go:build unit

package eppmock

import (
	"context"
	"errors"
	"testing"

	"github.com/riftcell/epp-test/pkg/fault"
)

func gateCalls(c *EPPContainer) map[string]func() error {
	ctx := context.Background()
	return map[string]func() error{
		"Faults":         func() error { _, err := c.Faults(ctx); return err },
		"SetFaults":      func() error { return c.SetFaults(ctx, fault.FaultProfile{}) },
		"SetFaultsYAML":  func() error { return c.SetFaultsYAML(ctx, "") },
		"ClearFaults":    func() error { return c.ClearFaults(ctx) },
		"CA":             func() error { _, err := c.CA(ctx); return err },
		"CAPool":         func() error { _, err := c.CAPool(ctx); return err },
		"Settle":         func() error { _, err := c.Settle(ctx); return err },
		"SetPassword":    func() error { return c.SetPassword(ctx, "a", "b") },
		"Sessions":       func() error { _, err := c.Sessions(ctx); return err },
		"ResetRegistrar": func() error { return c.ResetRegistrar(ctx, "reg-a") },
	}
}

func TestHelperGates(t *testing.T) {
	old := &EPPContainer{admin: true, labelKnown: true, imageLabel: "1.4.0", image: "x"}
	for name, call := range gateCalls(old) {
		if err := call(); !errors.Is(err, ErrImageTooOld) {
			t.Errorf("%s on 1.4.0: err = %v, want ErrImageTooOld", name, err)
		}
	}
	cur := &EPPContainer{admin: true, labelKnown: true, imageLabel: "1.5.0", image: "x", adminAddrOverride: "127.0.0.1:1"}
	for name, call := range gateCalls(cur) {
		if err := call(); errors.Is(err, ErrImageTooOld) {
			t.Errorf("%s on 1.5.0 refused: %v", name, err)
		}
	}
}
