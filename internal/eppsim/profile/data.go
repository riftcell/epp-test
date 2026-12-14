package profile

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"gopkg.in/yaml.v3"
)

// Data is the declarative part of a profile, parsed from data/<name>/profile.yaml.
type Data struct {
	Name     string        `yaml:"name"`
	ExtURIs  []ExtURI      `yaml:"ext_uris"`
	Defaults DataDefaults  `yaml:"defaults"`
	Fees     *FeeTable     `yaml:"fees"`
	Contact  *ContactRules `yaml:"contact"`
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
	if d.Defaults.TransferImmediate != nil {
		add(d.Defaults.TransferImmediate.Rules)
	}
	if d.Defaults.AuthInfoTTL != nil {
		add(d.Defaults.AuthInfoTTL.Rules)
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
	if t := d.Defaults.TransferImmediate; t != nil {
		cited("defaults.transfer_immediate", t.Rules)
	}
	if t := d.Defaults.AuthInfoTTL; t != nil {
		cited("defaults.auth_info_ttl", t.Rules)
		if dur, err := time.ParseDuration(t.Value); err != nil || dur <= 0 {
			bad("defaults.auth_info_ttl value %q must be a positive duration", t.Value)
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
	return d, errors.Join(errs...)
}
