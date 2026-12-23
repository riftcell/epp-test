package store

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// MaxPollTemplate is the longest accepted poll message template in bytes.
const MaxPollTemplate = 512

// PollTemplateClasses maps each templatable poll message class to its allowed placeholder names (without braces).
var PollTemplateClasses = map[string][]string{
	"purge":            {"name", "date", "registrar"},
	"expiry":           {"name", "date", "exdate", "registrar"},
	"autorenew":        {"name", "date", "exdate", "registrar"},
	"restore":          {"name", "date", "registrar", "result"},
	"status":           {"name", "date", "registrar", "status", "action"},
	"domain_transfer":  {"name", "date", "registrar", "status"},
	"contact_transfer": {"name", "date", "registrar", "status"},
	// status in the registry classes is the comma-joined statuses added or removed by the call.
	"registry_lock":   {"name", "date", "registrar", "status"},
	"registry_unlock": {"name", "date", "registrar", "status"},
	"suspend":         {"name", "date", "registrar"},
	"reinstate":       {"name", "date", "registrar"},
	"contact_cleanup": {"id", "date", "registrar"},
	// quarantine_purge is sent when a quarantine ends; it is always queued and not a --poll-events class.
	"quarantine_purge": {"name", "date", "registrar"},
	// pending_action is a template class only; it is not a --poll-events class.
	"pending_action": {"name", "date", "registrar", "action", "result"},
	// verification_* classes are the four steps of a verification case; they are always queued.
	"verification_open":   {"domain", "registrar", "opened", "deactivation", "deletion"},
	"verification_hold":   {"domain", "registrar", "opened", "deactivation", "deletion"},
	"verification_close":  {"domain", "registrar", "opened", "deactivation", "deletion"},
	"verification_delete": {"domain", "registrar", "opened", "deactivation", "deletion"},
}

var placeholderRE = regexp.MustCompile(`\{[a-z_]+\}`)

// ValidatePollTemplates checks template class keys, placeholders, braces, length and control characters.
func ValidatePollTemplates(m map[string]string) error {
	classes := make([]string, 0, len(PollTemplateClasses))
	for c := range PollTemplateClasses {
		classes = append(classes, c)
	}
	slices.Sort(classes)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var errs []error
	for _, k := range keys {
		allowed, ok := PollTemplateClasses[k]
		if !ok {
			errs = append(errs, fmt.Errorf("unknown poll template class %q (valid: %s)", k, strings.Join(classes, ", ")))
			continue
		}
		t := m[k]
		if t == "" {
			errs = append(errs, fmt.Errorf("poll template %q is empty (omit the key to keep the default text)", k))
			continue
		}
		if len(t) > MaxPollTemplate {
			errs = append(errs, fmt.Errorf("poll template %q exceeds %d bytes", k, MaxPollTemplate))
		}
		if strings.ContainsFunc(t, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			errs = append(errs, fmt.Errorf("poll template %q contains control characters", k))
		}
		for _, ph := range placeholderRE.FindAllString(t, -1) {
			if !slices.Contains(allowed, ph[1:len(ph)-1]) {
				errs = append(errs, fmt.Errorf("unknown placeholder %s in poll template %q (allowed: %s)", ph, k, strings.Join(allowed, ", ")))
			}
		}
		if rest := placeholderRE.ReplaceAllString(t, ""); strings.ContainsAny(rest, "{}") {
			errs = append(errs, fmt.Errorf("unbalanced brace in poll template %q", k))
		}
	}
	return errors.Join(errs...)
}

// ymd formats t as a UTC date for poll templates.
func ymd(t time.Time) string { return t.UTC().Format("2006-01-02") }

// hasPollTemplate reports whether a user template is set for class.
func (r *Registry) hasPollTemplate(class string) bool { return r.pollTemplates[class] != "" }

// pollText returns the template for class with vars substituted, or generic when no template is set.
func (r *Registry) pollText(class, generic string, vars map[string]string) string {
	t := r.pollTemplates[class]
	if t == "" {
		return generic
	}
	pairs := make([]string, 0, 2*len(vars))
	for k, v := range vars {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(t)
}
