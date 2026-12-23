package eppsim

import (
	"errors"
	"fmt"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// DurationNone is the sentinel for the literal "none" (lifecycle duration off); see store.DurationNone.
const DurationNone = store.DurationNone

var (
	// ErrLifecycleDefaultsNoProfile reports the lifecycle-defaults switch without a built-in profile.
	ErrLifecycleDefaultsNoProfile = errors.New("--lifecycle-defaults needs a built-in registry profile (nicat, internetx or eurid) or a profile file with a built-in base")
	// ErrLifecycleDefaultsStateless reports the lifecycle-defaults switch in stateless mode.
	ErrLifecycleDefaultsStateless = errors.New("--lifecycle-defaults requires --mode=stateful")
)

// CheckLifecycleDefaults validates the switch for mode m, the registry profile name (CLI --profile / Config.RegistryProfile)
// and an optional user profile (nil when none). The CLI calls it before startup (exit 2, D-12) and NewServer calls it too.
func CheckLifecycleDefaults(registryProfile string, user *profile.Profile, m Mode) error {
	if m == ModeStateless {
		return ErrLifecycleDefaultsStateless
	}
	if user != nil {
		return nil
	}
	if registryProfile == "" || registryProfile == "generic" {
		return ErrLifecycleDefaultsNoProfile
	}
	return nil
}

// LifecycleSource reports one effective lifecycle value and where it came from.
type LifecycleSource struct{ Setting, Value, Source string }

// LifecycleSources returns the effective lifecycle values with their sources in a fixed order, or nil when the
// lifecycle-defaults switch is off.
func (s *Server) LifecycleSources() []LifecycleSource {
	if s.lifecycleSources == nil {
		return nil
	}
	return append([]LifecycleSource(nil), s.lifecycleSources...)
}

type lifecycleLayer struct {
	label string // "profile-file" or "lifecycle-defaults:<profile>"
	owner string // profile name used in the note text
	set   *profile.LifecycleDefaults
}

func fmtLifecycleValue(v any) string {
	if d, ok := v.(time.Duration); ok {
		return store.FormatDuration(d)
	}
	return fmt.Sprintf("%v", v)
}

// mergeLifecycleLayers applies layers in priority order (highest first). Per setting: explicit wins; otherwise the
// first layer with a non-nil value wins and lower layers are skipped silently. applied records setting -> layer label.
func mergeLifecycleLayers(cfg *Config, layers []lifecycleLayer, applied map[string]string) []string {
	var notes []string
	e := cfg.Explicit
	// one reports the first layer carrying the setting; has is false when no layer does.
	step := func(flag string, explicit bool, pv, cv any, has func(*profile.LifecycleDefaults) bool, assign func(*profile.LifecycleDefaults)) {
		for _, l := range layers {
			if l.set == nil || !has(l.set) {
				continue
			}
			if explicit {
				notes = append(notes, fmt.Sprintf("profile=%s: %s=%v overridden by user (--%s=%v)", l.owner, flag, fmtLifecycleValue(pv), flag, fmtLifecycleValue(cv)))
				return
			}
			assign(l.set)
			applied[flag] = l.label
			notes = append(notes, fmt.Sprintf("profile=%s: set %s=%v (profile default)", l.owner, flag, fmtLifecycleValue(pv)))
			return
		}
	}
	// pick finds the first layer's value so the note can show it; generic helpers keep the per-setting code short.
	first := func(has func(*profile.LifecycleDefaults) bool) *profile.LifecycleDefaults {
		for _, l := range layers {
			if l.set != nil && has(l.set) {
				return l.set
			}
		}
		return nil
	}
	boolS := func(flag string, explicit bool, get func(*profile.LifecycleDefaults) *bool, cur bool, dst *bool) {
		has := func(l *profile.LifecycleDefaults) bool { return get(l) != nil }
		if l := first(has); l != nil {
			step(flag, explicit, *get(l), cur, has, func(l *profile.LifecycleDefaults) { *dst = *get(l) })
		}
	}
	durS := func(flag string, explicit bool, get func(*profile.LifecycleDefaults) *time.Duration, cur time.Duration, dst *time.Duration) {
		has := func(l *profile.LifecycleDefaults) bool { return get(l) != nil }
		if l := first(has); l != nil {
			step(flag, explicit, *get(l), cur, has, func(l *profile.LifecycleDefaults) { *dst = *get(l) })
		}
	}
	boolS("grace", e.Grace, func(l *profile.LifecycleDefaults) *bool { return l.Grace }, cfg.Grace, &cfg.Grace)
	durS("add-grace", e.AddGrace, func(l *profile.LifecycleDefaults) *time.Duration { return l.AddGrace }, cfg.AddGrace, &cfg.AddGrace)
	durS("renew-grace", e.RenewGrace, func(l *profile.LifecycleDefaults) *time.Duration { return l.RenewGrace }, cfg.RenewGrace, &cfg.RenewGrace)
	durS("autorenew-grace", e.AutoRenewGrace, func(l *profile.LifecycleDefaults) *time.Duration { return l.AutoRenewGrace }, cfg.AutoRenewGrace, &cfg.AutoRenewGrace)
	durS("transfer-grace", e.TransferGrace, func(l *profile.LifecycleDefaults) *time.Duration { return l.TransferGrace }, cfg.TransferGrace, &cfg.TransferGrace)
	{
		has := func(l *profile.LifecycleDefaults) bool { return l.ExDateMode != nil }
		if l := first(has); l != nil {
			step("exdate-mode", e.ExDateMode, *l.ExDateMode, cfg.ExDateMode, has, func(l *profile.LifecycleDefaults) { cfg.ExDateMode = *l.ExDateMode })
		}
	}
	durS("transfer-lock", e.TransferLock, func(l *profile.LifecycleDefaults) *time.Duration { return l.TransferLock }, cfg.TransferLock, &cfg.TransferLock)
	boolS("contact-transfer", e.ContactTransfer, func(l *profile.LifecycleDefaults) *bool { return l.ContactTransfer }, cfg.ContactTransfer, &cfg.ContactTransfer)
	boolS("host-attr", e.HostAttr, func(l *profile.LifecycleDefaults) *bool { return l.HostAttr }, cfg.HostAttr, &cfg.HostAttr)
	{
		has := func(l *profile.LifecycleDefaults) bool { return l.RestoreMode != nil }
		if l := first(has); l != nil {
			step("restore-mode", e.RestoreMode, *l.RestoreMode, cfg.RestoreMode, has, func(l *profile.LifecycleDefaults) { cfg.RestoreMode = *l.RestoreMode })
		}
	}
	{
		has := func(l *profile.LifecycleDefaults) bool { return l.PollFormat != nil }
		if l := first(has); l != nil {
			step("poll-format", e.PollFormat, *l.PollFormat, cfg.PollFormat, has, func(l *profile.LifecycleDefaults) { cfg.PollFormat = *l.PollFormat })
		}
	}
	boolS("rgp", e.RGP, func(l *profile.LifecycleDefaults) *bool { return l.RGP }, cfg.RGP, &cfg.RGP)
	durS("delete-grace", e.DeleteGrace, func(l *profile.LifecycleDefaults) *time.Duration { return l.DeleteGrace }, cfg.DeleteGrace, &cfg.DeleteGrace)
	durS("quarantine", e.Quarantine, func(l *profile.LifecycleDefaults) *time.Duration { return l.Quarantine }, cfg.Quarantine, &cfg.Quarantine)
	durS("transfer-window", cfg.TransferWindowExplicit, func(l *profile.LifecycleDefaults) *time.Duration { return l.TransferWindow }, cfg.TransferWindow, &cfg.TransferWindow)
	return notes
}

// lifecycleTTL returns the first layer's auth-info TTL.
func lifecycleTTL(layers []lifecycleLayer) (ttl time.Duration, reason, owner, label string, ok bool) {
	for _, l := range layers {
		if l.set != nil && l.set.AuthInfoTTL != nil {
			return *l.set.AuthInfoTTL, l.set.AuthInfoTTLReason, l.owner, l.label, true
		}
	}
	return 0, "", "", "", false
}

func buildLifecycleSources(cfg Config, authTTL time.Duration, applied map[string]string) []LifecycleSource {
	e := cfg.Explicit
	src := func(name string, explicit bool) string {
		if explicit {
			if v := cfg.ExplicitSource[name]; v != "" {
				return v
			}
			return "option"
		}
		if v := applied[name]; v != "" {
			return v
		}
		return "default"
	}
	exd := cfg.ExDateMode
	if exd == "" {
		exd = "off"
	}
	rm := cfg.RestoreMode
	if rm == "" {
		rm = "report"
	}
	pf := cfg.PollFormat
	if pf == "" {
		pf = "generic"
	}
	b := func(v bool) string { return fmt.Sprintf("%t", v) }
	d := store.FormatDuration
	return []LifecycleSource{
		{"grace", b(cfg.Grace), src("grace", e.Grace)},
		{"add-grace", d(cfg.AddGrace), src("add-grace", e.AddGrace)},
		{"renew-grace", d(cfg.RenewGrace), src("renew-grace", e.RenewGrace)},
		{"autorenew-grace", d(cfg.AutoRenewGrace), src("autorenew-grace", e.AutoRenewGrace)},
		{"transfer-grace", d(cfg.TransferGrace), src("transfer-grace", e.TransferGrace)},
		{"exdate-mode", exd, src("exdate-mode", e.ExDateMode)},
		{"host-attr", b(cfg.HostAttr), src("host-attr", e.HostAttr)},
		{"restore-mode", rm, src("restore-mode", e.RestoreMode)},
		{"poll-format", pf, src("poll-format", e.PollFormat)},
		{"transfer-lock", d(cfg.TransferLock), src("transfer-lock", e.TransferLock)},
		{"delete-grace", d(cfg.DeleteGrace), src("delete-grace", e.DeleteGrace)},
		{"quarantine", d(cfg.Quarantine), src("quarantine", e.Quarantine)},
		{"rgp", b(cfg.RGP), src("rgp", e.RGP)},
		{"rgp-redemption", d(cfg.RGPRedemption), src("rgp-redemption", false)},
		{"rgp-pending-delete", d(cfg.RGPPendingDelete), src("rgp-pending-delete", false)},
		{"rgp-pending-restore", d(cfg.RGPPendingRestore), src("rgp-pending-restore", false)},
		{"transfer-window", d(cfg.TransferWindow), src("transfer-window", cfg.TransferWindowExplicit)},
		{"auth-info-ttl", d(authTTL), src("auth-info-ttl", false)},
	}
}
