package eppmock

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRRIEnvMapping(t *testing.T) {
	o := newOptions([]Option{WithRRIStateful(), WithRRIPreset("denic-test"), WithRRIFaultMismatch("domain:info")})
	env := o.rriEnv()
	for k, v := range map[string]string{"RRI_MOCK_MODE": "stateful", "RRI_MOCK_PROFILE": "denic-test", "RRI_MOCK_FAULT_MISMATCH": "domain:info"} {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	if got := o.rriUnsupported(); got != "" {
		t.Errorf("rriUnsupported = %q", got)
	}
	if err := o.validateRRI(); err != nil {
		t.Errorf("validateRRI: %v", err)
	}
}

func TestRRIOptionsGated(t *testing.T) {
	o := newOptions([]Option{WithRRIStateful(), WithRRIPreset("generic"), WithRRIFaultMismatch("x")})
	for _, label := range []string{"1.4.0", ""} {
		if err := checkImageVersion("img", label, o.requires); !errors.Is(err, ErrImageTooOld) {
			t.Errorf("label %q: err = %v", label, err)
		}
	}
	if err := checkImageVersion("img", "1.5.0", o.requires); err != nil {
		t.Errorf("1.5.0: %v", err)
	}
}

func TestRunEPPRejectsRRIOnly(t *testing.T) {
	for name, opt := range map[string]Option{
		"WithRRIStateful":      WithRRIStateful(),
		"WithRRIPreset":        WithRRIPreset("generic"),
		"WithRRIFaultMismatch": WithRRIFaultMismatch("x"),
	} {
		_, err := RunEPP(context.Background(), opt)
		if !errors.Is(err, ErrRRIOnly) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRunRRIValidation(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		opts []Option
		want string
		is   error
	}{
		{"bad preset", []Option{WithRRIStateful(), WithRRIPreset("nicat")}, "unknown preset", nil},
		{"preset without stateful", []Option{WithRRIPreset("generic")}, "WithRRIPreset requires WithRRIStateful", nil},
		{"empty selector", []Option{WithRRIFaultMismatch("")}, "selector is empty", nil},
		{"admin without stateful", []Option{WithAdmin()}, "requires WithRRIStateful", nil},
		{"env conflict", []Option{WithRRIStateful(), WithEnv(map[string]string{"RRI_MOCK_MODE": "scripted"})}, "", ErrArgConflict},
		{"still EPP only", []Option{WithRRIStateful(), WithRGP(RGPPeriods{})}, "", ErrEPPOnly},
	}
	for _, c := range cases {
		_, err := RunRRI(ctx, c.opts...)
		if err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		if c.is != nil && !errors.Is(err, c.is) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	if err := newOptions([]Option{WithRRIStateful(), WithEnv(map[string]string{"RRI_MOCK_MODE": "stateful"})}).validateRRI(); err != nil {
		t.Errorf("identical env value rejected: %v", err)
	}
}

func TestRRIAdminEnv(t *testing.T) {
	o := newOptions([]Option{WithRRIStateful(), WithAdmin(), WithAdminToken("tok")})
	if err := o.validateRRI(); err != nil {
		t.Fatal(err)
	}
	env := o.rriEnv()
	if env["RRI_MOCK_ADMIN_ADDR"] != "0.0.0.0:7702" || env["RRI_MOCK_ADMIN_TOKEN"] != "tok" {
		t.Errorf("env = %v", env)
	}
	o = newOptions([]Option{WithRRIStateful(), WithAdmin()})
	if err := o.resolveAdminTokenFrom(rriAdminTokenEnv); err != nil || len(o.adminToken) != 32 {
		t.Errorf("token = %q, %v", o.adminToken, err)
	}
}
