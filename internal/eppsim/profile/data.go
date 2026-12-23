package profile

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Data is the declarative part of a profile, parsed from data/<name>/profile.yaml.
type Data struct {
	Name    string   `yaml:"name"`
	ExtURIs []ExtURI `yaml:"ext_uris"`
	// ExtAliases are accepted at login and in commands but never advertised in the greeting.
	ExtAliases []ExtAliasData `yaml:"ext_aliases"`
	Defaults   DataDefaults   `yaml:"defaults"`
	Fees       *FeeTable      `yaml:"fees"`
	Contact    *ContactRules  `yaml:"contact"`

	Lifecycle *LifecycleSetData `yaml:"lifecycle_defaults"`

	// ScheduledDelete turns on the registry-side scheduled delete (domain-ext:delete schedule/cancel, EURid).
	ScheduledDelete bool `yaml:"scheduled_delete"`
	// ScheduledDeleteLocks selects the nic.at scheduled-delete style: pendingDelete shown, renew and transfer
	// refused (2304), scheduled delete wins over autorenew. Only meaningful with ScheduledDelete.
	ScheduledDeleteLocks *CitedFlag `yaml:"scheduled_delete_locks"`
	// Withdraw names the pseudo-registrar a withdrawn domain moves to (nic.at).
	Withdraw *WithdrawData `yaml:"withdraw"`

	// Verification holds the default deadlines of a verification case (nicat).
	Verification *VerificationData `yaml:"verification"`

	// PollMessages are built-in poll message templates per class (eurid only), each citing ledger rules.
	PollMessages map[string]CitedString `yaml:"poll_messages"`

	// PollFormat is the profile's own poll message format, used when the poll format is profile.
	PollFormat *PollFormatData `yaml:"poll_format"`
}

// PollFormatData is the profile's own poll message format: the classes it renders (Mapped, with per-class
// values in Classes where the format needs them) and the classes that stay generic (Unmapped). Together they
// list every poll template class exactly once.
type PollFormatData struct {
	Mapped   []string                 `yaml:"mapped"`
	Unmapped []string                 `yaml:"unmapped"`
	Classes  map[string]PollClassData `yaml:"classes"`
	Rules    []string                 `yaml:"rules"`
}

// PollClassData holds the values of one mapped class; which fields apply depends on the profile.
type PollClassData struct {
	Type    string `yaml:"type"`
	Context string `yaml:"context"`
	Action  string `yaml:"action"`
	Code    string `yaml:"code"`
}

// VerificationData is the default timing of a verification case: serverHold Deactivate after opening and
// deletion DeleteAfterHold after the hold (time.ParseDuration syntax).
type VerificationData struct {
	Deactivate      string   `yaml:"deactivate"`
	DeleteAfterHold string   `yaml:"delete_after_hold"`
	Rules           []string `yaml:"rules"`
}

// WithdrawData configures the nic.at withdraw command.
type WithdrawData struct {
	Registrar string   `yaml:"registrar"`
	Rules     []string `yaml:"rules"`
}

// ExtAliasData maps an alternative namespace URI a client may declare to the advertised canonical URI.
type ExtAliasData struct {
	Alias     string   `yaml:"alias"`
	Canonical string   `yaml:"canonical"`
	Rules     []string `yaml:"rules"`
}

// ExtURI is one extension namespace advertised in the greeting.
type ExtURI struct {
	URI   string   `yaml:"uri"`
	Rules []string `yaml:"rules"`
}

// DataDefaults are per-profile behaviour defaults.
type DataDefaults struct {
	TransferImmediate *CitedBool     `yaml:"transfer_immediate"`
	AuthInfoTTL       *CitedDuration `yaml:"auth_info_ttl"`
}

// CitedBool is a boolean backed by ledger rules.
type CitedBool struct {
	Value bool     `yaml:"value"`
	Rules []string `yaml:"rules"`
}

// CitedDuration is a duration (time.ParseDuration, > 0) backed by ledger rules.
type CitedDuration struct {
	Value string   `yaml:"value"`
	Rules []string `yaml:"rules"`
}

// CitedString is a string value backed by ledger rules.
type CitedString struct {
	Value string   `yaml:"value"`
	Rules []string `yaml:"rules"`
}

// LifecycleSetData is the built-in lifecycle default set of a profile (--lifecycle-defaults). Durations use
// time.ParseDuration syntax (no "d" unit: 5d is 120h) or the literal none.
type LifecycleSetData struct {
	Grace          *CitedBool     `yaml:"grace"`
	AddGrace       *CitedDuration `yaml:"add_grace"`
	RenewGrace     *CitedDuration `yaml:"renew_grace"`
	AutoRenewGrace *CitedDuration `yaml:"auto_renew_grace"`
	TransferGrace  *CitedDuration `yaml:"transfer_grace"`
	ExDateMode     *CitedString   `yaml:"exdate_mode"`
	TransferLock   *CitedDuration `yaml:"transfer_lock"`
	TransferWindow *CitedDuration `yaml:"transfer_window"`
	AuthInfoTTL    *CitedDuration `yaml:"auth_info_ttl"`
	Quarantine     *CitedDuration `yaml:"quarantine"`
	RGP            *CitedBool     `yaml:"rgp"`
	// HostAttr turns inline nameservers (hostAttr) on under --lifecycle-defaults.
	HostAttr *CitedBool `yaml:"host_attr"`
	// PollFormat selects the poll message format (generic or profile) under --lifecycle-defaults.
	PollFormat *CitedString `yaml:"poll_format"`
	// Rules cite ledger rows that document values the set deliberately does NOT apply (grace none, quarantine, redemption).
	Rules []string `yaml:"rules"`
}

// durations returns the cited duration fields keyed by their yaml name.
func (l *LifecycleSetData) durations() map[string]*CitedDuration {
	return map[string]*CitedDuration{
		"add_grace": l.AddGrace, "renew_grace": l.RenewGrace, "auto_renew_grace": l.AutoRenewGrace,
		"transfer_grace": l.TransferGrace, "transfer_lock": l.TransferLock,
		"transfer_window": l.TransferWindow, "auth_info_ttl": l.AuthInfoTTL, "quarantine": l.Quarantine,
	}
}

// FeeTable is the fee extension price data.
type FeeTable struct {
	Currency string       `yaml:"currency"`
	Rules    []string     `yaml:"rules"`
	Prices   []FeePrice   `yaml:"prices"`
	Premium  *PremiumRule `yaml:"premium"`
}

// FeePrice is the price of one command in one TLD.
type FeePrice struct {
	TLD     string `yaml:"tld"`
	Command string `yaml:"command"`
	Amount  string `yaml:"amount"`
}

// PremiumRule marks names with a prefix as premium.
type PremiumRule struct {
	Prefix string   `yaml:"prefix"`
	Amount string   `yaml:"amount"`
	Rules  []string `yaml:"rules"`
}

// ContactRules are contact-related data.
type ContactRules struct {
	Types *CitedList `yaml:"types"`
	// AutoHandle makes a create with the literal id "auto" (any case) generate a handle.
	AutoHandle *AutoHandleData `yaml:"auto_handle"`
	// AllowEmptyAuthInfo accepts a blank contact pw on create and update.
	AllowEmptyAuthInfo *CitedFlag `yaml:"allow_empty_authinfo"`
}

// AutoHandleData describes a generated contact handle: Length characters from Alphabet, then Suffix.
type AutoHandleData struct {
	Length   int      `yaml:"length"`
	Suffix   string   `yaml:"suffix"`
	Alphabet string   `yaml:"alphabet"`
	Rules    []string `yaml:"rules"`
}

// CitedFlag is a boolean setting backed by ledger rules.
type CitedFlag struct {
	Value bool     `yaml:"value"`
	Rules []string `yaml:"rules"`
}

// CitedList is a list of values backed by ledger rules.
type CitedList struct {
	Values []string `yaml:"values"`
	Rules  []string `yaml:"rules"`
}

var (
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	amountRe   = regexp.MustCompile(`^\d+\.\d{2}$`)
)

// RuleRefs returns every rule id cited anywhere in d, deduplicated and sorted.
func (d Data) RuleRefs() []string {
	seen := map[string]bool{}
	add := func(ids []string) {
		for _, id := range ids {
			seen[id] = true
		}
	}
	for _, e := range d.ExtURIs {
		add(e.Rules)
	}
	for _, e := range d.ExtAliases {
		add(e.Rules)
	}
	if d.Defaults.TransferImmediate != nil {
		add(d.Defaults.TransferImmediate.Rules)
	}
	if d.Defaults.AuthInfoTTL != nil {
		add(d.Defaults.AuthInfoTTL.Rules)
	}
	if l := d.Lifecycle; l != nil {
		add(l.Rules)
		if l.Grace != nil {
			add(l.Grace.Rules)
		}
		if l.RGP != nil {
			add(l.RGP.Rules)
		}
		if l.ExDateMode != nil {
			add(l.ExDateMode.Rules)
		}
		if l.HostAttr != nil {
			add(l.HostAttr.Rules)
		}
		if l.PollFormat != nil {
			add(l.PollFormat.Rules)
		}
		for _, c := range l.durations() {
			if c != nil {
				add(c.Rules)
			}
		}
	}
	if d.ScheduledDeleteLocks != nil {
		add(d.ScheduledDeleteLocks.Rules)
	}
	if d.Withdraw != nil {
		add(d.Withdraw.Rules)
	}
	if d.Verification != nil {
		add(d.Verification.Rules)
	}
	for _, m := range d.PollMessages {
		add(m.Rules)
	}
	if d.PollFormat != nil {
		add(d.PollFormat.Rules)
	}
	if d.Fees != nil {
		add(d.Fees.Rules)
		if d.Fees.Premium != nil {
			add(d.Fees.Premium.Rules)
		}
	}
	if d.Contact != nil && d.Contact.Types != nil {
		add(d.Contact.Types.Rules)
	}
	if d.Contact != nil && d.Contact.AutoHandle != nil {
		add(d.Contact.AutoHandle.Rules)
	}
	if d.Contact != nil && d.Contact.AllowEmptyAuthInfo != nil {
		add(d.Contact.AllowEmptyAuthInfo.Rules)
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// parseData strictly decodes and validates profile.yaml for the profile called name.
func parseData(name string, b []byte) (Data, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var d Data
	if err := dec.Decode(&d); err != nil {
		return Data{}, fmt.Errorf("profile %s: profile.yaml: %w", name, err)
	}
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("profile %s: profile.yaml: "+format, append([]any{name}, args...)...))
	}
	cited := func(what string, rules []string) {
		if len(rules) == 0 {
			bad("%s cites no ledger rule", what)
		}
	}
	if d.Name != name {
		bad("name %q does not match directory %q", d.Name, name)
	}
	for _, e := range d.ExtURIs {
		if e.URI == "" {
			bad("ext_uris entry with empty uri")
		}
		cited("ext_uri "+e.URI, e.Rules)
	}
	for _, e := range d.ExtAliases {
		if e.Alias == "" || e.Canonical == "" {
			bad("ext_aliases entry needs alias and canonical")
		}
		cited("ext_alias "+e.Alias, e.Rules)
	}
	if f := d.ScheduledDeleteLocks; f != nil {
		cited("scheduled_delete_locks", f.Rules)
		if f.Value && !d.ScheduledDelete {
			bad("scheduled_delete_locks needs scheduled_delete")
		}
	}
	if w := d.Withdraw; w != nil {
		cited("withdraw", w.Rules)
		if w.Registrar == "" {
			bad("withdraw.registrar is required")
		}
	}
	if v := d.Verification; v != nil {
		cited("verification", v.Rules)
		for k, val := range map[string]string{"deactivate": v.Deactivate, "delete_after_hold": v.DeleteAfterHold} {
			if dur, err := time.ParseDuration(val); err != nil || dur <= 0 {
				bad("verification.%s value %q must be a positive duration", k, val)
			}
		}
	}
	if t := d.Defaults.TransferImmediate; t != nil {
		cited("defaults.transfer_immediate", t.Rules)
	}
	if t := d.Defaults.AuthInfoTTL; t != nil {
		cited("defaults.auth_info_ttl", t.Rules)
		if dur, err := time.ParseDuration(t.Value); err != nil || dur <= 0 {
			bad("defaults.auth_info_ttl value %q must be a positive duration", t.Value)
		}
	}
	if l := d.Lifecycle; l != nil {
		if l.Grace != nil {
			cited("lifecycle_defaults.grace", l.Grace.Rules)
		}
		if l.RGP != nil {
			cited("lifecycle_defaults.rgp", l.RGP.Rules)
		}
		if l.HostAttr != nil {
			cited("lifecycle_defaults.host_attr", l.HostAttr.Rules)
		}
		if m := l.PollFormat; m != nil {
			cited("lifecycle_defaults.poll_format", m.Rules)
			if _, err := store.ParsePollFormat(m.Value); err != nil {
				bad("lifecycle_defaults.poll_format: %v", err)
			}
		}
		if m := l.ExDateMode; m != nil {
			cited("lifecycle_defaults.exdate_mode", m.Rules)
			if _, err := store.ParseExDateMode(m.Value); err != nil {
				bad("lifecycle_defaults.exdate_mode: %v", err)
			}
		}
		for key, c := range l.durations() {
			if c == nil {
				continue
			}
			cited("lifecycle_defaults."+key, c.Rules)
			dur, err := store.ParseDurationNone(c.Value)
			if err != nil || (dur < 0 && dur != store.DurationNone) {
				bad("lifecycle_defaults.%s value %q must be a duration >= 0 or none", key, c.Value)
			} else if key == "auth_info_ttl" && dur <= 0 {
				bad("lifecycle_defaults.auth_info_ttl value %q must be a positive duration", c.Value)
			}
		}
	}
	if f := d.Fees; f != nil {
		cited("fees", f.Rules)
		if !currencyRe.MatchString(f.Currency) {
			bad("fees.currency %q must be three upper-case letters", f.Currency)
		}
		for _, p := range f.Prices {
			if !amountRe.MatchString(p.Amount) {
				bad("fees price %s/%s amount %q must look like 12.00", p.TLD, p.Command, p.Amount)
			}
		}
		if p := f.Premium; p != nil {
			cited("fees.premium", p.Rules)
			if !amountRe.MatchString(p.Amount) {
				bad("fees.premium amount %q must look like 12.00", p.Amount)
			}
		}
	}
	if d.Contact != nil && d.Contact.Types != nil {
		cited("contact.types", d.Contact.Types.Rules)
	}
	if d.Contact != nil && d.Contact.AutoHandle != nil {
		a := d.Contact.AutoHandle
		cited("contact.auto_handle", a.Rules)
		if a.Length < 1 || a.Alphabet == "" || a.Length+utf8.RuneCountInString(a.Suffix) > 16 {
			bad("contact.auto_handle needs length >= 1, an alphabet, and length plus suffix <= 16 characters")
		}
	}
	if d.Contact != nil && d.Contact.AllowEmptyAuthInfo != nil {
		cited("contact.allow_empty_authinfo", d.Contact.AllowEmptyAuthInfo.Rules)
	}
	if pf := d.PollFormat; pf != nil {
		cited("poll_format", pf.Rules)
		seen := map[string]string{}
		for list, names := range map[string][]string{"mapped": pf.Mapped, "unmapped": pf.Unmapped} {
			for _, c := range names {
				if _, ok := store.PollTemplateClasses[c]; !ok {
					bad("poll_format.%s: unknown class %q", list, c)
				}
				if prev, dup := seen[c]; dup {
					bad("poll_format: class %q listed in %s and %s", c, prev, list)
				}
				seen[c] = list
			}
		}
		for c := range store.PollTemplateClasses {
			if _, ok := seen[c]; !ok {
				bad("poll_format: class %q is neither mapped nor unmapped", c)
			}
		}
		for c := range pf.Classes {
			if seen[c] != "mapped" {
				bad("poll_format.classes: %q is not a mapped class", c)
			}
		}
	}
	if len(d.PollMessages) > 0 {
		tm := make(map[string]string, len(d.PollMessages))
		for k, m := range d.PollMessages {
			cited("poll_messages."+k, m.Rules)
			tm[k] = m.Value
		}
		if err := store.ValidatePollTemplates(tm); err != nil {
			bad("poll_messages: %v", err)
		}
	}
	return d, errors.Join(errs...)
}
