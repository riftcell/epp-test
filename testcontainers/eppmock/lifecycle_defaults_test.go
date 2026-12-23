package eppmock

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLifecycleDefaultsArgs(t *testing.T) {
	cases := []struct {
		name string
		opts []Option
		want []string
	}{
		{"switch", []Option{WithMode(ModeStateful), WithProfile(ProfileInternetX), WithLifecycleDefaults()},
			[]string{"-mode", "stateful", "-profile", "internetx", "-lifecycle-defaults"}},
		{"grace none", []Option{WithRGP(RGPPeriods{}), WithGrace(GracePeriods{Add: GraceNone, Renew: GraceNone, AutoRenew: GraceNone, Transfer: GraceNone})},
			[]string{"-rgp", "-grace", "-add-grace", "none", "-renew-grace", "none", "-autorenew-grace", "none", "-transfer-grace", "none"}},
		{"transfer lock none", []Option{WithTransferLock(GraceNone)}, []string{"-transfer-lock", "none"}},
		{"delete grace none", []Option{WithDeleteGrace(GraceNone)}, []string{"-delete-grace", "none"}},
		{"rgp none", []Option{WithRGP(RGPPeriods{Redemption: GraceNone, PendingDelete: GraceNone, PendingRestore: GraceNone})},
			[]string{"-rgp", "-rgp-redemption", "none", "-rgp-pending-delete", "none", "-rgp-pending-restore", "none"}},
		{"zero unset", []Option{WithRGP(RGPPeriods{}), WithGrace(GracePeriods{})}, []string{"-rgp", "-grace"}},
	}
	for _, c := range cases {
		o := build(c.opts...)
		if err := o.validateEPP(); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := o.eppArgs(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v want %v", c.name, got, c.want)
		}
	}
}

func TestLifecycleDefaultsTypedValues(t *testing.T) {
	o := build(WithLifecycleDefaults(), WithTransferLock(GraceNone))
	m := o.typedValues()
	if v := m["lifecycle-defaults"]; v.option != "WithLifecycleDefaults" || v.value != "true" {
		t.Errorf("lifecycle-defaults = %+v", v)
	}
	if v := m["transfer-lock"]; v.value != "none" {
		t.Errorf("transfer-lock = %+v", v)
	}
}

func TestLifecycleDefaultsValidation(t *testing.T) {
	cases := []struct {
		name string
		opts []Option
		want string
	}{
		{"no profile", []Option{WithLifecycleDefaults()}, "WithLifecycleDefaults requires WithProfile(nicat|internetx|eurid) or WithProfileFile"},
		{"generic", []Option{WithProfile(ProfileGeneric), WithLifecycleDefaults()}, "WithLifecycleDefaults requires WithProfile"},
		{"stateless", []Option{WithProfileFileBytes([]byte("x")), WithMode(ModeStateless), WithLifecycleDefaults()}, "WithProfileFile requires WithMode(ModeStateful)"},
		{"negative", []Option{WithTransferLock(-time.Second)}, "duration must not be negative"},
		{"negative grace", []Option{WithGrace(GracePeriods{Add: -time.Second}), WithRGP(RGPPeriods{})}, "duration must not be negative"},
	}
	for _, c := range cases {
		err := build(c.opts...).validateEPP()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	err := build(WithProfile(ProfileInternetX), WithMode(ModeStateless), WithLifecycleDefaults()).validateEPP()
	if err == nil {
		t.Error("stateless with profile: want error")
	}
	err = build(WithProfile(ProfileInternetX), WithProfileFileBytes([]byte("x")), WithLifecycleDefaults()).validateEPP()
	if !errors.Is(err, ErrArgConflict) {
		t.Errorf("profile+file: %v", err)
	}
	// generic profile with a profile file and the switch is accepted by the option check
	if err := build(WithProfileFileBytes([]byte("x")), WithLifecycleDefaults()).validateEPP(); err != nil {
		t.Errorf("file only: %v", err)
	}
}

func TestLifecycleDefaultsImageGate(t *testing.T) {
	for name, opt := range map[string]Option{
		"WithLifecycleDefaults": WithLifecycleDefaults(),
		"GraceNone":             WithTransferLock(GraceNone),
	} {
		o := build(opt)
		err := checkImageVersion("img", "1.4.0", o.requires)
		if !errors.Is(err, ErrImageTooOld) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v", name, err)
		}
		if err := checkImageVersion("img", "1.5.0", o.requires); err != nil {
			t.Errorf("%s at 1.5.0: %v", name, err)
		}
	}
}
