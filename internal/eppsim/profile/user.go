package profile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// MaxUserProfileFile is the largest accepted user profile file in bytes.
const MaxUserProfileFile = 256 << 10

var userNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// scalarOrMap decodes either a plain scalar or a {value, rules} mapping. rules are accepted and ignored (D-13).
type scalarOrMap[T any] struct {
	Value T
}

func (s *scalarOrMap[T]) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Decode(&s.Value) //nolint:wrapcheck // yaml.v3 errors carry line context
	case yaml.MappingNode:
		found := false
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			switch k.Value {
			case "value":
				found = true
				if err := v.Decode(&s.Value); err != nil {
					return err //nolint:wrapcheck // yaml.v3 errors carry line context
				}
			case "rules":
				var ignored []string
				if err := v.Decode(&ignored); err != nil {
					return err //nolint:wrapcheck // yaml.v3 errors carry line context
				}
			default:
				return fmt.Errorf("line %d: field %s not found in type %T", k.Line, k.Value, s.Value)
			}
		}
		if !found {
			return fmt.Errorf("line %d: mapping needs a value key", n.Line)
		}
		return nil
	default:
		return fmt.Errorf("line %d: expected a scalar or a {value, rules} mapping", n.Line)
	}
}

type userFile struct {
	Name         string            `yaml:"name"`
	Base         string            `yaml:"base"`
	ExtURIs      *[]ExtURI         `yaml:"ext_uris"`
	Defaults     userDefaults      `yaml:"defaults"`
	Fees         *userFees         `yaml:"fees"`
	Contact      *userContact      `yaml:"contact"`
	PollMessages map[string]string `yaml:"poll_messages"`
}

type userDefaults struct {
	TransferImmediate *scalarOrMap[bool]   `yaml:"transfer_immediate"`
	AuthInfoTTL       *scalarOrMap[string] `yaml:"auth_info_ttl"`
	Grace             *scalarOrMap[bool]   `yaml:"grace"`
	AddGrace          *scalarOrMap[string] `yaml:"add_grace"`
	RenewGrace        *scalarOrMap[string] `yaml:"renew_grace"`
	AutoRenewGrace    *scalarOrMap[string] `yaml:"auto_renew_grace"`
	TransferGrace     *scalarOrMap[string] `yaml:"transfer_grace"`
	ExDateMode        *scalarOrMap[string] `yaml:"exdate_mode"`
	TransferLock      *scalarOrMap[string] `yaml:"transfer_lock"`
	ContactTransfer   *scalarOrMap[bool]   `yaml:"contact_transfer"`
	HostAttr          *scalarOrMap[bool]   `yaml:"host_attr"`
	RestoreMode       *scalarOrMap[string] `yaml:"restore_mode"`
	PollFormat        *scalarOrMap[string] `yaml:"poll_format"`
	RGP               *scalarOrMap[bool]   `yaml:"rgp"`
	DeleteGrace       *scalarOrMap[string] `yaml:"delete_grace"`
	Quarantine        *scalarOrMap[string] `yaml:"quarantine"`
}

type userFees struct {
	Currency *string      `yaml:"currency"`
	Rules    []string     `yaml:"rules"`
	Prices   *[]FeePrice  `yaml:"prices"`
	Premium  *PremiumRule `yaml:"premium"`
}

type userContact struct {
	Types *userTypes `yaml:"types"`
}

type userTypes struct {
	Values *[]string `yaml:"values"`
	Rules  []string  `yaml:"rules"`
}

// LoadFile reads and parses a user profile file.
func LoadFile(path string) (*Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("profile file %s: %w", path, err)
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // read-only handle
	b, err := io.ReadAll(io.LimitReader(f, MaxUserProfileFile+1))
	if err != nil {
		return nil, fmt.Errorf("profile file %s: %w", path, err)
	}
	return ParseUser(path, b)
}

// ParseUser parses a user profile file; src names the source in errors.
func ParseUser(src string, b []byte) (*Profile, error) {
	if len(b) > MaxUserProfileFile {
		return nil, fmt.Errorf("profile file %s: exceeds %d bytes", src, MaxUserProfileFile)
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var uf userFile
	if err := dec.Decode(&uf); err != nil {
		return nil, fmt.Errorf("profile file %s: %w", src, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("profile file %s: multiple YAML documents are not allowed", src)
	}

	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("profile file %s: "+format, append([]any{src}, args...)...))
	}
	switch {
	case uf.Name == "":
		bad("name is required")
	case builders[uf.Name] != nil:
		bad("name %q is a built-in profile", uf.Name)
	case !userNameRe.MatchString(uf.Name):
		bad("name %q must match %s", uf.Name, userNameRe)
	}
	baseName := uf.Base
	if baseName == "" {
		baseName = "generic"
	}
	base, err := Get(baseName)
	if err != nil {
		bad("base %q is not valid (want generic, nicat, internetx or eurid)", uf.Base)
		return nil, errors.Join(errs...)
	}

	d := base.data
	d.Name = uf.Name
	if uf.ExtURIs != nil {
		d.ExtURIs = append([]ExtURI(nil), *uf.ExtURIs...)
		for _, e := range d.ExtURIs {
			if e.URI == "" {
				bad("ext_uris entry with empty uri")
			}
		}
	}
	if v := uf.Defaults.TransferImmediate; v != nil {
		d.Defaults.TransferImmediate = &CitedBool{Value: v.Value}
	}
	if v := uf.Defaults.AuthInfoTTL; v != nil {
		if dur, err := time.ParseDuration(v.Value); err != nil || dur <= 0 {
			bad("defaults.auth_info_ttl %q must be a positive duration", v.Value)
		}
		d.Defaults.AuthInfoTTL = &CitedDuration{Value: v.Value}
	}
	if f := uf.Fees; f != nil {
		var nf FeeTable
		if d.Fees != nil {
			nf = *d.Fees
		}
		if f.Currency != nil {
			nf.Currency = *f.Currency
		}
		if f.Prices != nil {
			nf.Prices = append([]FeePrice(nil), *f.Prices...)
		}
		if f.Premium != nil {
			nf.Premium = f.Premium
		}
		if !currencyRe.MatchString(nf.Currency) {
			bad("fees.currency %q must be three upper-case letters", nf.Currency)
		}
		for _, p := range nf.Prices {
			if !amountRe.MatchString(p.Amount) {
				bad("fees price %s/%s amount %q must look like 12.00", p.TLD, p.Command, p.Amount)
			}
		}
		if p := nf.Premium; p != nil && !amountRe.MatchString(p.Amount) {
			bad("fees.premium amount %q must look like 12.00", p.Amount)
		}
		d.Fees = &nf
	}
	if c := uf.Contact; c != nil && c.Types != nil && c.Types.Values != nil {
		d.Contact = &ContactRules{Types: &CitedList{Values: append([]string(nil), (*c.Types.Values)...)}}
	}

	lc := &LifecycleDefaults{}
	if v := uf.Defaults.Grace; v != nil {
		lc.Grace = &v.Value
	}
	if v := uf.Defaults.ContactTransfer; v != nil {
		lc.ContactTransfer = &v.Value
	}
	if v := uf.Defaults.RGP; v != nil {
		lc.RGP = &v.Value
	}
	if v := uf.Defaults.HostAttr; v != nil {
		lc.HostAttr = &v.Value
	}
	if v := uf.Defaults.RestoreMode; v != nil {
		if _, err := store.ParseRestoreMode(v.Value); err != nil {
			bad("defaults.restore_mode: %v", err)
		} else {
			s := v.Value
			lc.RestoreMode = &s
		}
	}
	if v := uf.Defaults.PollFormat; v != nil {
		if _, err := store.ParsePollFormat(v.Value); err != nil {
			bad("defaults.poll_format: %v", err)
		} else {
			s := v.Value
			lc.PollFormat = &s
		}
	}
	dur := func(name string, v *scalarOrMap[string], minDur time.Duration, dst **time.Duration) {
		if v == nil {
			return
		}
		x, err := store.ParseDurationNone(v.Value)
		switch {
		case err != nil:
			bad("defaults.%s %q is not a duration", name, v.Value)
		case x == store.DurationNone:
			*dst = &x // none: valid for every lifecycle duration
		case x < minDur || (minDur > 0 && x == 0):
			bad("defaults.%s %q is out of range", name, v.Value)
		default:
			*dst = &x
		}
	}
	dur("add_grace", uf.Defaults.AddGrace, 1, &lc.AddGrace)
	dur("renew_grace", uf.Defaults.RenewGrace, 1, &lc.RenewGrace)
	dur("auto_renew_grace", uf.Defaults.AutoRenewGrace, 1, &lc.AutoRenewGrace)
	dur("transfer_grace", uf.Defaults.TransferGrace, 1, &lc.TransferGrace)
	dur("transfer_lock", uf.Defaults.TransferLock, 0, &lc.TransferLock)
	dur("delete_grace", uf.Defaults.DeleteGrace, 0, &lc.DeleteGrace)
	dur("quarantine", uf.Defaults.Quarantine, 0, &lc.Quarantine)
	if v := uf.Defaults.ExDateMode; v != nil {
		if _, err := store.ParseExDateMode(v.Value); err != nil {
			bad("defaults.exdate_mode: %v", err)
		} else {
			s := v.Value
			lc.ExDateMode = &s
		}
	}

	if len(uf.PollMessages) > 0 {
		if err := store.ValidatePollTemplates(uf.PollMessages); err != nil {
			bad("poll_messages: %v", err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	p := newProfile(uf.Name, d, base.ledger, base.hooks)
	p.user, p.source, p.base = true, "file", baseName
	p.lifecycle = lc
	if len(uf.PollMessages) > 0 {
		p.templates = maps.Clone(uf.PollMessages)
	}
	return p, nil
}
