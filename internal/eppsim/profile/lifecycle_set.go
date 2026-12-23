package profile

import (
	"fmt"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// LifecycleSet is a built-in profile's lifecycle default set with its ledger citations.
type LifecycleSet struct {
	Values *LifecycleDefaults
	Cites  map[string][]string // setting name -> ledger rule ids; names: grace, add-grace, renew-grace, autorenew-grace, transfer-grace, exdate-mode, transfer-lock, transfer-window, auth-info-ttl, rgp
	Notes  []string            // ledger rule ids documenting values the set does not apply
}

// LifecycleSet returns the built-in lifecycle default set, or nil for generic and for profiles without one.
// It is consulted only when --lifecycle-defaults is on; Defaults().Lifecycle never carries it.
func (p *Profile) LifecycleSet() *LifecycleSet {
	d := p.data.Lifecycle
	if d == nil || p.user {
		return nil
	}
	v := &LifecycleDefaults{}
	s := &LifecycleSet{Values: v, Cites: map[string][]string{}, Notes: append([]string(nil), d.Rules...)}
	if g := d.Grace; g != nil {
		b := g.Value
		v.Grace = &b
		s.Cites["grace"] = g.Rules
	}
	if g := d.RGP; g != nil {
		b := g.Value
		v.RGP = &b
		s.Cites["rgp"] = g.Rules
	}
	if g := d.HostAttr; g != nil {
		b := g.Value
		v.HostAttr = &b
		s.Cites["host-attr"] = g.Rules
	}
	if m := d.PollFormat; m != nil {
		x := m.Value
		v.PollFormat = &x
		s.Cites["poll-format"] = m.Rules
	}
	if m := d.ExDateMode; m != nil {
		x := m.Value
		v.ExDateMode = &x
		s.Cites["exdate-mode"] = m.Rules
	}
	dur := func(c *CitedDuration, name string, dst **time.Duration) {
		if c == nil {
			return
		}
		x, err := store.ParseDurationNone(c.Value)
		if err != nil {
			return // parseData rejected this already
		}
		*dst = &x
		s.Cites[name] = c.Rules
	}
	dur(d.AddGrace, "add-grace", &v.AddGrace)
	dur(d.RenewGrace, "renew-grace", &v.RenewGrace)
	dur(d.AutoRenewGrace, "autorenew-grace", &v.AutoRenewGrace)
	dur(d.TransferGrace, "transfer-grace", &v.TransferGrace)
	dur(d.TransferLock, "transfer-lock", &v.TransferLock)
	dur(d.TransferWindow, "transfer-window", &v.TransferWindow)
	dur(d.AuthInfoTTL, "auth-info-ttl", &v.AuthInfoTTL)
	dur(d.Quarantine, "quarantine", &v.Quarantine)
	if v.AuthInfoTTL != nil {
		id := ""
		if r := s.Cites["auth-info-ttl"]; len(r) > 0 {
			id = r[0]
		}
		v.AuthInfoTTLReason = fmt.Sprintf("[%s] authInfo expired: valid for %d days after it was set", id, int(*v.AuthInfoTTL/(24*time.Hour)))
	}
	return s
}

// Active returns the settings that are not off (grace true, duration > 0, exdate-mode other than off, rgp true),
// keyed like Cites. Off values (none, false) are documented but have nothing to exercise.
func (s *LifecycleSet) Active() map[string][]string {
	out := map[string][]string{}
	if s == nil || s.Values == nil {
		return out
	}
	v := s.Values
	on := func(name string, ok bool) {
		if ok {
			out[name] = s.Cites[name]
		}
	}
	pos := func(d *time.Duration) bool { return d != nil && *d > 0 }
	on("grace", v.Grace != nil && *v.Grace)
	on("add-grace", pos(v.AddGrace))
	on("renew-grace", pos(v.RenewGrace))
	on("autorenew-grace", pos(v.AutoRenewGrace))
	on("transfer-grace", pos(v.TransferGrace))
	on("exdate-mode", v.ExDateMode != nil && *v.ExDateMode != "off" && *v.ExDateMode != "")
	on("transfer-lock", pos(v.TransferLock))
	on("transfer-window", pos(v.TransferWindow))
	on("auth-info-ttl", pos(v.AuthInfoTTL))
	on("quarantine", pos(v.Quarantine))
	on("rgp", v.RGP != nil && *v.RGP)
	// host-attr is deliberately not listed: the scenario pack drives hostObj only, so coverage must not require it.
	return out
}
