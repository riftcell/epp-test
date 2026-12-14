package profile

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Confidence says how well a rule is backed by evidence.
type Confidence string

// Confidence levels.
const (
	Documented Confidence = "documented"
	Inferred   Confidence = "inferred"
	Guess      Confidence = "guess"
	Verified   Confidence = "verified" // reserved: rejected by ValidateLedger until OT&E testing happens (D-02)
)

// Source is the evidence behind a rule.
type Source struct {
	URL       string `yaml:"url"`
	Section   string `yaml:"section"`   // optional anchor/section
	Retrieved string `yaml:"retrieved"` // YYYY-MM-DD
}

// Rule is one ledger entry.
type Rule struct {
	ID          string     `yaml:"id"`
	Confidence  Confidence `yaml:"confidence"`
	Description string     `yaml:"description"`
	Source      Source     `yaml:"source"`
}

// Ledger is the evidence ledger of one profile.
type Ledger struct {
	Profile string `yaml:"profile"`
	Rules   []Rule `yaml:"rules"`
}

// RuleIDPattern is the shape of every rule id.
var RuleIDPattern = regexp.MustCompile(`^(nicat|internetx|eurid)(\.[a-z0-9-]+){2,}$`)

// Doc markers delimiting the generated ledger table in docs/profiles/<name>.md.
const (
	DocBegin = "<!-- ledger:begin -->"
	DocEnd   = "<!-- ledger:end -->"
)

// ParseLedger strictly decodes a ledger.yaml.
func ParseLedger(b []byte) (Ledger, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var l Ledger
	if err := dec.Decode(&l); err != nil {
		return Ledger{}, fmt.Errorf("ledger.yaml: %w", err)
	}
	return l, nil
}

// ValidateLedger checks l against the evidence rules (PROF-02); all problems are reported together.
func ValidateLedger(profile string, l Ledger) error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("ledger %s: "+format, append([]any{profile}, args...)...))
	}
	if l.Profile != profile {
		bad("profile field %q does not match %q", l.Profile, profile)
	}
	if len(l.Rules) == 0 {
		bad("no rules")
	}
	seen := map[string]bool{}
	for _, r := range l.Rules {
		id := r.ID
		if seen[id] {
			bad("rule %s: duplicate id", id)
		}
		seen[id] = true
		if !RuleIDPattern.MatchString(id) {
			bad("rule %s: id does not match %s", id, RuleIDPattern)
		} else if !strings.HasPrefix(id, profile+".") {
			bad("rule %s: id prefix does not match profile %s", id, profile)
		}
		if strings.TrimSpace(r.Description) == "" {
			bad("rule %s: empty description", id)
		}
		if r.Source.URL == "" {
			bad("rule %s: empty source.url", id)
		} else if u, err := url.Parse(r.Source.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			bad("rule %s: source.url %q must be an http(s) URL with a host", id, r.Source.URL)
		}
		if r.Source.Retrieved == "" {
			bad("rule %s: empty source.retrieved", id)
		} else if _, err := time.Parse("2006-01-02", r.Source.Retrieved); err != nil {
			bad("rule %s: source.retrieved %q must be YYYY-MM-DD", id, r.Source.Retrieved)
		}
		switch r.Confidence {
		case Documented, Inferred, Guess:
		case Verified:
			bad("rule %s: confidence verified is reserved until OT&E verification", id)
		case "":
			bad("rule %s: empty confidence", id)
		default:
			bad("rule %s: confidence %q must be documented, inferred or guess", id, r.Confidence)
		}
	}
	return errors.Join(errs...)
}

func cell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.ReplaceAll(s, "\n", " ")
}

// RenderTable renders the ledger as a markdown table in file order.
func RenderTable(l Ledger) string {
	var b strings.Builder
	b.WriteString("| Rule | Confidence | Description | Source | Retrieved |\n")
	b.WriteString("|------|------------|-------------|--------|-----------|\n")
	for _, r := range l.Rules {
		label := r.Source.Section
		if label == "" {
			label = r.Source.URL
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | [%s](%s) | %s |\n",
			cell(r.ID), cell(string(r.Confidence)), cell(r.Description), cell(label), r.Source.URL, cell(r.Source.Retrieved))
	}
	return b.String()
}

// SpliceDoc replaces the text between the doc markers with table.
func SpliceDoc(doc, table string) (string, error) {
	i := strings.Index(doc, DocBegin)
	j := strings.Index(doc, DocEnd)
	if i < 0 || j < 0 || j < i {
		return "", fmt.Errorf("doc is missing the %s / %s markers", DocBegin, DocEnd)
	}
	return doc[:i+len(DocBegin)] + "\n" + table + doc[j:], nil
}
